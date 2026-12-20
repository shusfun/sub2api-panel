import {useEffect, useState, type ReactNode} from "react";
import type {z} from "zod";
import {api, streamSnapshot, type UsageStreamStatus} from "@/lib/http";
import {onResourceCacheClear, useResource} from "@/lib/requests";
import {page} from "@/schemas";
import {PagedTable, type Column, type TableSelection, type TableSort} from "./data-table";
import {DataCardGrid, MappedDataCard, type DataCardExtras} from "./data-card";
import type {ListLayout} from "./view-layout";
import {buildLiveTableURL, mergeQueryParams, useSiteKey, withSiteKey} from "../domain/site-scope";

const pageMemory = new Map<string, number>();
onResourceCacheClear(() => {
  pageMemory.clear();
});

export function RemoteTable<Schema extends z.ZodTypeAny, ID extends string | number = string | number>({
  path,
  schema,
  columns,
  rowID,
  label,
  revision = 0,
  onRowClick,
  activeRowID,
  selection,
  sort,
  onSort,
  onItemsLoaded,
  onTotalLoaded,
  empty,
  fallback,
  pinActions,
  renderItems,
  view = "table",
  cardExtras,
  loadPage,
  livePath,
  holdLiveUpdates = false,
  onLiveStatus,
}: {
  path: string;
  schema: Schema;
  columns: readonly Column<z.output<Schema>>[];
  rowID: (row: z.output<Schema>) => ID;
  label: string;
  revision?: number;
  onRowClick?: (row: z.output<Schema>) => void;
  activeRowID?: string | number;
  selection?: TableSelection<ID>;
  sort?: TableSort;
  onSort?: (next: TableSort | undefined) => void;
  onItemsLoaded?: (items: z.output<Schema>[]) => void;
  /** 当前筛选条件下的总条数；上游没给总数时为 undefined。 */
  onTotalLoaded?: (total: number | undefined) => void;
  empty?: ReactNode;
  fallback?: ReactNode;
  pinActions?: boolean;
  /** 可选自定义分页加载器，用于适配 {items, total, page, page_size, pages} 等非 more 契约。 */
  loadPage?: (url: string) => Promise<{items: z.output<Schema>[]; more: boolean; pages?: number; total?: number}>;
  livePath?: string;
  holdLiveUpdates?: boolean;
  onLiveStatus?: (status: UsageStreamStatus) => void;
  view?: ListLayout;
  cardExtras?: (row: z.output<Schema>) => DataCardExtras;
  renderItems?: (rows: z.output<Schema>[], stale: boolean) => ReactNode;
}) {
  const siteKey = useSiteKey();
  const scopedPath = siteKey ? withSiteKey(path, siteKey) : path;
  const [current, setPage] = useState(() => ({path: scopedPath, number: pageMemory.get(scopedPath) ?? 1}));
  const number = current.path === scopedPath ? current.number : (pageMemory.get(scopedPath) ?? 1);
  const url = mergeQueryParams(scopedPath, {page: String(number)});
  const data = useResource(() => (loadPage ? loadPage(url) : api(url, page(schema))), url, true, revision);

  const liveURL = livePath ? buildLiveTableURL(livePath, url, siteKey) : undefined;
  const [incoming, setIncoming] = useState<{url: string; value: NonNullable<typeof data>["value"]}>();
  const [applied, setApplied] = useState<typeof incoming>();
  useEffect(() => {
    if (!liveURL) return;
    const controller = new AbortController();
    void streamSnapshot(liveURL, page(schema), value => {
      if (!controller.signal.aborted) setIncoming({url: liveURL, value});
    }, status => {
      if (!controller.signal.aborted) onLiveStatus?.(status);
    }, controller.signal);
    return () => controller.abort();
  }, [liveURL, schema, onLiveStatus]);
  useEffect(() => {
    if (!holdLiveUpdates && incoming?.url === liveURL) setApplied(incoming);
  }, [holdLiveUpdates, incoming, liveURL]);
  const live = applied?.url === liveURL ? applied?.value : undefined;
  const state = live ? {value: live, loading: false, stale: false} : data;
  useEffect(() => {
    if (state?.value?.items && !state.stale) onItemsLoaded?.(state.value.items);
  }, [state?.stale, state?.value?.items, onItemsLoaded]);
  const loadedTotal = state?.value && !state.stale ? state.value.total : null;
  useEffect(() => {
    if (loadedTotal !== null) onTotalLoaded?.(loadedTotal);
  }, [loadedTotal, onTotalLoaded]);

  return (
    <PagedTable
      state={state}
      columns={columns}
      rowID={rowID}
      label={label}
      number={number}
      onChange={next => {
        pageMemory.set(scopedPath, next);
        setPage({path: scopedPath, number: next});
      }}
      onRowClick={onRowClick}
      activeRowID={activeRowID}
      selection={selection}
      sort={sort}
      onSort={onSort}
      empty={empty}
      fallback={fallback ?? (view === "cards" ? <DataCardGrid loading>{null}</DataCardGrid> : undefined)}
      pinActions={pinActions}
      renderItems={renderItems ?? (view === "cards" ? (rows) => (
        <DataCardGrid empty={empty} ariaLabel={label}>
          {rows.map(row => {
            const id = rowID(row);
            const extra = cardExtras?.(row);
            return (
              <MappedDataCard
                key={id}
                row={row}
                columns={columns}
                extras={{
                  ...extra,
                  selected: extra?.selected ?? (activeRowID !== undefined && activeRowID === id),
                  onClick: extra?.onClick ?? (onRowClick ? () => onRowClick(row) : undefined),
                }}
              />
            );
          })}
        </DataCardGrid>
      ) : undefined)}
    />
  );
}
