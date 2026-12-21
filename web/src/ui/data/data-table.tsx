import type {ReactNode} from "react";
import {Checkbox} from "../primitives/checkbox";
import {SortDirectionIcon} from "../icons/icons";
import {EmptyState, Resource, TableSkeleton} from "../patterns/feedback";
import {Pagination} from "./pagination";
import {Table, TableBody, TableCell, TableHead, TableHeader, TableRow} from "./table";

export type TableSort = {
  id: string;
  dir: "asc" | "desc";
};

export type CardSlot =
  | "title"
  | "subtitle"
  | "status"
  | "metric"
  | "secondary"
  | "stat"
  | "tag"
  | "action";

export type ColumnCardConfig<Row> = {
  slot: CardSlot;
  label?: string;
  render?: (row: Row) => ReactNode;
  tone?: (row: Row) => "neutral" | "ok" | "warn" | "bad" | "accent" | "muted" | undefined;
};

export type ColumnWidth =
  | "primary"
  | "text"
  | "short"
  | "status"
  | "number"
  | "time"
  | "meter"
  | "action";

export type Column<Row> = {
  id: string;
  title: string;
  align?: "number" | "end" | "center";
  width?: ColumnWidth;
  grow?: boolean;
  sortable?: boolean;
  hideWhenNarrow?: boolean;
  hideWhenCompact?: boolean;
  render: (row: Row) => ReactNode;
  /** 可选：卡片视图槽位映射，与表格共用同一份字段定义与口径。 */
  card?: ColumnCardConfig<Row>;
};

export type TableSelection<ID extends string | number = number, Row = never> = {
  selected: readonly ID[];
  onChange: (next: ID[]) => void;
  /** 可选：逐行判断是否允许勾选；返回 false 的行不可勾选，全部不可勾选时隐藏勾选列。 */
  canSelectRow?: (row: Row) => boolean;
  /** 可选：逐行提供勾选框的可访问名称，避免暴露内部数字 ID。 */
  rowLabel?: (row: Row, index: number) => string;
};

export function computeTableSelection<Row, ID extends string | number>(
  rows: readonly Row[],
  rowID: (row: Row) => ID,
  selection?: TableSelection<ID, Row>,
): {
  showSelection: boolean;
  selectableIDs: ID[];
  selectableSet: Set<ID>;
  allVisibleSelected: boolean;
} {
  if (!selection) {
    return {showSelection: false, selectableIDs: [], selectableSet: new Set(), allVisibleSelected: false};
  }
  const selectableIDs = selection.canSelectRow
    ? rows.filter(selection.canSelectRow).map(row => rowID(row))
    : rows.map(row => rowID(row));
  const showSelection = !selection.canSelectRow || selectableIDs.length > 0;
  const allVisibleSelected = selectableIDs.length > 0 && selectableIDs.every(id => selection.selected.includes(id));
  return {
    showSelection,
    selectableIDs,
    selectableSet: new Set(selectableIDs),
    allVisibleSelected,
  };
}

export function DataTable<Row, ID extends string | number = string | number>({
  columns,
  rows,
  rowID,
  label,
  onRowClick,
  activeRowID,
  selection,
  sort,
  onSort,
  stale,
  empty,
  motion = false,
  pinActions = false,
}: {
  columns: readonly Column<Row>[];
  rows: readonly Row[];
  rowID: (row: Row) => ID;
  label: string;
  onRowClick?: (row: Row) => void;
  activeRowID?: string | number;
  selection?: TableSelection<ID, Row>;
  sort?: TableSort;
  onSort?: (next: TableSort | undefined) => void;
  stale?: boolean;
  empty?: ReactNode;
  motion?: boolean;
  pinActions?: boolean;
}) {
  if (!rows.length) return <>{empty ?? <EmptyState title="暂无记录" />}</>;

  const {showSelection, selectableIDs, selectableSet, allVisibleSelected} = computeTableSelection(rows, rowID, selection);

  const toggleAll = (checked: boolean) => {
    if (!selection || !showSelection) return;
    if (checked) {
      selection.onChange([...new Set([...selection.selected, ...selectableIDs])]);
    } else {
      selection.onChange(selection.selected.filter(id => !selectableSet.has(id)));
    }
  };

  const toggleOne = (id: ID, checked: boolean) => {
    if (!selection || !selectableSet.has(id)) return;
    selection.onChange(
      checked
        ? [...new Set([...selection.selected, id])]
        : selection.selected.filter(item => item !== id),
    );
  };

  const cycleSort = (id: string) => {
    if (!onSort) return;
    if (!sort || sort.id !== id) onSort({id, dir: "desc"});
    else if (sort.dir === "desc") onSort({id, dir: "asc"});
    else onSort(undefined);
  };

  return (
    <div className="obs-table-wrap" data-stale={stale || undefined}>
      {stale && <div className="obs-loading-bar" aria-hidden />}
      <Table aria-label={label} data-selection={showSelection || undefined} data-pin-actions={pinActions || undefined} data-compact={columns.length <= 7 || undefined}>
        <TableHeader>
          <TableRow>
            {showSelection && (
              <TableHead scope="col" className="swift-select-col">
                <Checkbox checked={allVisibleSelected} onChange={toggleAll} label={`全选当前页 ${label}`} />
              </TableHead>
            )}
            {columns.map((column, index) => {
              const dir = sort?.id === column.id ? sort.dir : "none";
              const ariaSort = column.sortable && onSort ? (dir === "asc" ? "ascending" : dir === "desc" ? "descending" : "none") : undefined;
              const align = column.align ?? (column.width === "number" ? "number" : column.width === "action" ? "end" : undefined);
              const isGrow = column.grow || column.width === "primary" || undefined;
              return (
                <TableHead
                  key={column.id}
                  scope="col"
                  aria-sort={ariaSort}
                  data-align={align}
                  data-width={column.width}
                  data-grow={isGrow}
                  data-pinned={index === 0 ? "identity" : pinActions && index === columns.length - 1 ? "actions" : undefined}
                  data-hide-narrow={column.hideWhenNarrow || undefined}
                  data-hide-compact={column.hideWhenCompact || undefined}
                >
                  {column.sortable && onSort ? (
                    <button
                      type="button"
                      className="weir-table-sort-btn"
                      data-align={align}
                      onClick={() => cycleSort(column.id)}
                    >
                      <span>{column.title}</span>
                      <SortDirectionIcon direction={dir} />
                    </button>
                  ) : (
                    column.title
                  )}
                </TableHead>
              );
            })}
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row, rowIndex) => {
            const id = rowID(row);
            const selected = activeRowID !== undefined && activeRowID === id;
            const selectable = selectableSet.has(id);
            const checked = selection && selectable ? selection.selected.includes(id) : false;
            const checkLabel = selection?.rowLabel ? selection.rowLabel(row, rowIndex) : `选择第 ${rowIndex + 1} 行`;
            return (
              <TableRow
                key={id}
                data-motion-key={motion ? id : undefined}
                data-state={selected ? "active" : checked ? "selected" : undefined}
                data-clickable={onRowClick ? "true" : undefined}
                onClick={onRowClick ? () => onRowClick(row) : undefined}
                tabIndex={onRowClick ? 0 : undefined}
                onKeyDown={onRowClick ? event => {
                  if (event.target !== event.currentTarget || (event.key !== "Enter" && event.key !== " ")) return;
                  event.preventDefault();
                  onRowClick(row);
                } : undefined}
              >
                {showSelection && (
                  <TableCell className="swift-select-col" onClick={e => e.stopPropagation()}>
                    <Checkbox checked={checked} disabled={!selectable} onChange={next => toggleOne(id, next)} label={checkLabel} />
                  </TableCell>
                )}
                {columns.map((column, index) => {
                  const align = column.align ?? (column.width === "number" ? "number" : column.width === "action" ? "end" : undefined);
                  const isGrow = column.grow || column.width === "primary" || undefined;
                  return (
                    <TableCell
                      key={column.id}
                      data-align={align}
                      data-width={column.width}
                      data-grow={isGrow}
                      data-pinned={index === 0 ? "identity" : pinActions && index === columns.length - 1 ? "actions" : undefined}
                      data-hide-narrow={column.hideWhenNarrow || undefined}
                      data-hide-compact={column.hideWhenCompact || undefined}
                    >
                      {index === 0 ? <div className="table-identity-content">{column.render(row)}</div> : column.render(row)}
                    </TableCell>
                  );
                })}
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}

export function PagedTable<Row, ID extends string | number = string | number>({
  state,
  columns,
  rowID,
  label,
  number,
  onChange,
  onRowClick,
  activeRowID,
  selection,
  sort,
  onSort,
  empty,
  fallback,
  pinActions,
  renderItems,
}: {
  state?: {value?: {items: Row[]; more: boolean; pages?: number}; error?: string; loading?: boolean; stale?: boolean};
  columns: readonly Column<Row>[];
  rowID: (row: Row) => ID;
  label: string;
  number: number;
  onChange: (page: number) => void;
  onRowClick?: (row: Row) => void;
  activeRowID?: string | number;
  selection?: TableSelection<ID, Row>;
  sort?: TableSort;
  onSort?: (next: TableSort | undefined) => void;
  empty?: ReactNode;
  fallback?: ReactNode;
  pinActions?: boolean;
  renderItems?: (rows: Row[], stale: boolean) => ReactNode;
}) {
  return <>
    <Resource state={state} fallback={fallback ?? <TableSkeleton rows={5} />}>
      {(data, {stale}) => renderItems ? (data.items.length ? renderItems(data.items, stale) : <>{empty ?? <EmptyState title="暂无记录" />}</>) : (
        <DataTable
          rows={data.items}
          columns={columns}
          rowID={rowID}
          label={label}
          onRowClick={onRowClick}
          activeRowID={activeRowID}
          selection={selection}
          sort={sort}
          onSort={onSort}
          stale={stale}
          empty={empty}
          pinActions={pinActions}
        />
      )}
    </Resource>
    <Pagination
      number={number}
      more={state?.value?.more ?? false}
      pages={state?.value?.pages}
      onChange={onChange}
      label={label + "翻页"}
    />
  </>;
}
