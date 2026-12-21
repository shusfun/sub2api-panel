import {Check, ChevronsUpDown} from "lucide-react";
import {cn} from "cn";
import {selectTriggerClass} from "../patterns/combobox";
import {useFieldControl} from "../patterns/field";
import {useId, useRef, useState, type ReactNode, type RefObject} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {date, statusLabel} from "@/lib/format";
import {platformToneStyle} from "@/lib/platforms";
import {useResource} from "@/lib/requests";
import {Badge} from "../primitives/badge";
import {Button} from "../primitives/button";
import {PlatformBadge, PlatformMark, platformLabel} from "./entity";
import {EmptyState, ErrorLine, GroupCardsSkeleton, Resource} from "../patterns/feedback";
import {Form} from "../patterns/form";
import {Input} from "../primitives/input";
import {Overlay} from "../patterns/overlay";
import {Status} from "../primitives/status";
import {Tooltip} from "../primitives/tooltip";
import {useSiteKey, withSiteKey} from "./site-scope";

const groupOption = z.object({
  id: z.number().int().positive(),
  name: z.string(),
  platform: z.string(),
  status: z.string(),
  is_exclusive: z.boolean().optional(),
  subscription_type: z.string(),
  rate_multiplier: z.number(),
  health: z.string().optional(),
  health_score: z.number().nullable().optional(),
});

const userGroupOption = z.object({
  id: z.number().int().positive(),
  name: z.string(),
  platform: z.string(),
  status: z.string(),
  is_exclusive: z.boolean(),
}).strict();

type Choice = {
  id: number;
  name: string;
  platform?: string;
  status?: string;
  is_exclusive?: boolean;
  subscription_type?: string;
  expires_at?: string;
  rate_multiplier?: number;
  health?: string;
  health_score?: number | null;
};

type GroupSource = {
  platform?: string;
  subscriptionOnly?: boolean;
  privateOnly?: boolean;
  revision?: number;
  endpoint?: "/admin/groups/all" | "/admin/users/group-options";
  siteKey?: string;
};

export function useGroups({revision, endpoint = "/admin/groups/all", siteKey: explicitSiteKey}: GroupSource, enabled = true) {
  const scopeSiteKey = useSiteKey();
  const siteKey = explicitSiteKey || scopeSiteKey;
  const path = withSiteKey(endpoint, siteKey);
  const schema: z.ZodType<Choice[]> = endpoint === "/admin/users/group-options" ? z.array(userGroupOption) : z.array(groupOption);
  return useResource(() => api(path, schema), path, enabled, revision);
}

export function PlanIdentity({item}: {item: Choice}) {
  return (
    <span className="plan-identity">
      <strong>{item.name}</strong>
      {item.platform && <PlatformBadge platform={item.platform} />}
      {item.is_exclusive !== undefined && <Badge variant="tag">{item.is_exclusive ? "私有" : "公开"}</Badge>}
      {item.status && <Status value={item.status} />}
      {item.expires_at && <span>{date(item.expires_at)} 到期</span>}
      {item.rate_multiplier !== undefined && <span>{item.rate_multiplier}×</span>}
      {item.health && item.health !== "unknown" && item.health !== "unavailable" && <Status value={item.health} />}
      {item.health_score != null && <span>{item.health_score} 分</span>}
    </span>
  );
}

function filterSourceGroups(
  all: readonly Choice[],
  source: GroupSource,
  selected: readonly number[],
  activeOnly?: boolean,
) {
  return all.filter(group =>
    (!source.privateOnly || group.is_exclusive) &&
    (!source.platform || group.platform === source.platform || group.platform === "composite") &&
    (!source.subscriptionOnly || group.subscription_type === "subscription") &&
    (!activeOnly || group.status === "active" || selected.includes(group.id)),
  );
}

/** 统一的彩色分组卡片网格内核：同时支撑多选、单选、弹窗与只读预览。 */
function GroupCardGrid({
  items,
  selected,
  onChange,
  multiple,
  allowEmpty = true,
  activeOnly,
  readOnly,
  emptyLabel = "不指定分组",
  scrollThreshold = 6,
}: {
  items: readonly Choice[];
  selected: readonly number[];
  onChange?: (ids: number[]) => void;
  multiple?: boolean;
  allowEmpty?: boolean;
  activeOnly?: boolean;
  readOnly?: boolean;
  emptyLabel?: string;
  scrollThreshold?: number;
}) {
  const [search, setSearch] = useState("");
  const needle = search.trim().toLocaleLowerCase();
  const filtered = needle
    ? items.filter(item =>
        item.name.toLocaleLowerCase().includes(needle) ||
        (item.platform ? platformLabel(item.platform).toLocaleLowerCase().includes(needle) : false) ||
        String(item.id).includes(needle),
      )
    : items;
  const selectable = filtered.filter(item => !activeOnly || !item.status || item.status === "active");
  const allSelected = selectable.length > 0 && selectable.every(item => selected.includes(item.id));
  const showToolbar = items.length > scrollThreshold;

  function pick(id: number) {
    if (!onChange || readOnly) return;
    if (multiple) {
      onChange(selected.includes(id) ? selected.filter(v => v !== id) : [...selected, id]);
    } else {
      onChange(selected.includes(id) && allowEmpty ? [] : [id]);
    }
  }

  return (
    <div className="group-card-picker" role={multiple ? "group" : "radiogroup"} aria-label="选择分组">
      {showToolbar && (
        <div className="group-card-bar">
          <Input
            type="search"
            aria-label="筛选分组"
            placeholder={`筛选分组（共 ${items.length} 个）`}
            value={search}
            onChange={e => setSearch(e.target.value)}
          />
          {!readOnly && (
            <div className="group-card-bar-actions">
              {multiple && (
                <Button
                  size="xs"
                  variant="ghost"
                  disabled={!selectable.length}
                  onClick={() => {
                    const ids = new Set(selectable.map(item => item.id));
                    onChange?.(allSelected ? selected.filter(id => !ids.has(id)) : [...new Set([...selected, ...ids])]);
                  }}
                >
                  {allSelected ? "取消全选" : "全选"}
                </Button>
              )}
              {allowEmpty && selected.length > 0 && (
                <Button size="xs" variant="ghost" onClick={() => onChange?.([])}>
                  清空{multiple ? ` (${selected.length})` : ""}
                </Button>
              )}
            </div>
          )}
        </div>
      )}

      {filtered.length === 0 ? (
        <div className="group-card-empty">{items.length === 0 ? "暂无可选调度分组" : "没有匹配的分组"}</div>
      ) : (
        <div className="group-card-grid" data-scrollable={showToolbar || undefined}>
          {!readOnly && !multiple && allowEmpty && !needle && (
            <button
              type="button"
              role="radio"
              aria-checked={selected.length === 0}
              className="group-card group-card-neutral"
              data-selected={selected.length === 0 || undefined}
              onClick={() => onChange?.([])}
            >
              <span className="group-card-top">
                <span className="group-card-name">{emptyLabel}</span>
                {selected.length === 0 && <span className="group-card-check" aria-hidden><Check /></span>}
              </span>
              <span className="group-card-meta"><span>默认 / 清除绑定</span></span>
            </button>
          )}
          {filtered.map(item => {
            const checked = selected.includes(item.id);
            const disabled = Boolean(activeOnly && item.status && item.status !== "active" && !checked);
            const toneStyle = item.platform ? platformToneStyle(item.platform) : undefined;
            if (readOnly) {
              return (
                <div key={item.id} className="group-card" style={toneStyle} data-readonly>
                  <span className="group-card-top">
                    {item.platform && <span className="group-card-logo" aria-hidden><PlatformMark platform={item.platform} /></span>}
                    <span className="group-card-name" title={item.name}>{item.name}</span>
                  </span>
                  <span className="group-card-meta">
                    {item.platform && <span className="group-card-plat">{platformLabel(item.platform)}</span>}
                    {item.rate_multiplier !== undefined && <span className="weir-digits">×{item.rate_multiplier}</span>}
                    {item.is_exclusive && <span className="group-card-tag">私有</span>}
                    {item.subscription_type === "subscription" && <span className="group-card-tag">订阅</span>}
                    {item.expires_at && <span>{date(item.expires_at)} 到期</span>}
                  </span>
                </div>
              );
            }
            return (
              <button
                key={item.id}
                type="button"
                role={multiple ? undefined : "radio"}
                aria-pressed={multiple ? checked : undefined}
                aria-checked={multiple ? undefined : checked}
                className="group-card"
                style={toneStyle}
                data-selected={checked || undefined}
                disabled={disabled}
                onClick={() => pick(item.id)}
              >
                <span className="group-card-top">
                  {item.platform && <span className="group-card-logo" aria-hidden><PlatformMark platform={item.platform} /></span>}
                  <span className="group-card-name" title={item.name}>{item.name}</span>
                  {checked && <span className="group-card-check" aria-hidden><Check /></span>}
                </span>
                <span className="group-card-meta">
                  {item.platform && <span className="group-card-plat">{platformLabel(item.platform)}</span>}
                  {item.rate_multiplier !== undefined && <span className="weir-digits">×{item.rate_multiplier}</span>}
                  {item.is_exclusive && <span className="group-card-tag">私有</span>}
                  {item.subscription_type === "subscription" && <span className="group-card-tag">订阅</span>}
                  {item.status && item.status !== "active" && <span className="group-card-tag" data-tone="warn">{statusLabel(item.status)}</span>}
                </span>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

export function GroupDialog({
  title,
  onClose,
  onApply,
  value = [],
  multiple,
  allowEmpty,
  activeOnly,
  source,
  busy,
  error,
  children,
  finalFocus,
  applyLabel = "应用",
  applyDisabled,
}: {
  title: string;
  onClose: () => void;
  onApply: (ids: number[], fields: FormData) => void;
  value?: readonly number[];
  multiple?: boolean;
  allowEmpty?: boolean;
  activeOnly?: boolean;
  source: GroupSource;
  busy?: boolean;
  error?: string;
  children?: ReactNode;
  finalFocus?: RefObject<HTMLElement | null>;
  applyLabel?: string;
  applyDisabled?: boolean;
}) {
  const formID = useId();
  const resource = useGroups(source);
  const [draft, setDraft] = useState<number[]>();
  const items = filterSourceGroups(resource?.value ?? [], source, value, activeOnly);
  const selected = draft ?? value.filter(id => items.some(item => item.id === id) || !source.privateOnly);
  return (
    <Overlay
      open
      title={title}
      onClose={onClose}
      busy={busy}
      finalFocus={finalFocus}
      footer={
        <div className="form-actions">
          <Button variant="outline" onClick={onClose}>取消</Button>
          <Button
            type="submit"
            form={formID}
            busy={busy}
            disabled={applyDisabled || !resource?.value || !!resource.error || (!allowEmpty && !selected.length)}
          >
            {applyLabel}
          </Button>
        </div>
      }
    >
      <Form id={formID} busy={busy} onSubmit={event => onApply(selected, new FormData(event.currentTarget))}>
        <Resource state={resource}>
          {() =>
            items.length === 0 ? (
              <EmptyState title="没有可选分组" />
            ) : (
              <GroupCardGrid
                items={items}
                selected={selected}
                onChange={setDraft}
                multiple={multiple}
                allowEmpty={allowEmpty}
                activeOnly={activeOnly}
                scrollThreshold={4}
              />
            )
          }
        </Resource>
        {children}
        <ErrorLine value={error ?? ""} />
      </Form>
    </Overlay>
  );
}

export function GroupSelect({
  value,
  onChange,
  placeholder = "选择分组",
  clearable = true,
  variant = "filter",
  ...source
}: GroupSource & {
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  clearable?: boolean;
  variant?: "filter" | "cards";
}) {
  const {clearError} = useFieldControl();
  const selectedIDs = value ? [Number(value)] : [];

  if (variant === "cards") {
    const resource = useGroups(source);
    const activeOnly = Boolean(source.subscriptionOnly && !clearable);
    const items = filterSourceGroups(resource?.value ?? [], source, selectedIDs, activeOnly);
    return (
      <Resource state={resource} fallback={<GroupCardsSkeleton />}>
        {() => (
          <GroupCardGrid
            items={items}
            selected={selectedIDs}
            allowEmpty={clearable}
            activeOnly={activeOnly}
            emptyLabel={placeholder}
            onChange={ids => {
              clearError?.();
              onChange(ids.length ? String(ids[0]) : "");
            }}
          />
        )}
      </Resource>
    );
  }

  return (
    <GroupTrigger
      value={selectedIDs}
      onChange={ids => onChange(ids.length ? String(ids[0]) : "")}
      placeholder={placeholder}
      source={source}
      clearable={clearable}
    />
  );
}

export function MultiGroupSelect({
  value,
  onChange,
  ...source
}: GroupSource & {value: readonly number[]; onChange: (ids: number[]) => void}) {
  const {clearError} = useFieldControl();
  const resource = useGroups(source);
  const items = filterSourceGroups(resource?.value ?? [], source, value, true);
  return (
    <Resource state={resource} fallback={<GroupCardsSkeleton />}>
      {() => (
        <GroupCardGrid
          items={items}
          selected={value}
          multiple
          allowEmpty
          activeOnly
          onChange={ids => {
            clearError?.();
            onChange(ids);
          }}
        />
      )}
    </Resource>
  );
}

function GroupTrigger({
  value,
  onChange,
  placeholder,
  source,
  clearable,
  multiple,
}: {
  value: readonly number[];
  onChange: (ids: number[]) => void;
  placeholder: string;
  source: GroupSource;
  clearable: boolean;
  multiple?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const {attributes, clearError} = useFieldControl();
  const options = useGroups(source, value.length === 1);
  const item = options?.value?.find(group => group.id === value[0]);
  return (
    <>
      <div className="obs-combobox">
        <button
          ref={trigger}
          {...attributes}
          type="button"
          className={cn(selectTriggerClass, "obs-group-trigger", value.length > 0 && "is-active")}
          aria-haspopup="dialog"
          aria-expanded={open}
          onClick={() => setOpen(true)}
        >
          {item?.platform && <span className="obs-combobox-icon" aria-hidden><PlatformMark platform={item.platform} colored /></span>}
          <span className="obs-combobox-value">
            {value.length > 1 ? `已选 ${value.length} 个分组` : item ? item.name : value.length ? `分组 #${value[0]}` : placeholder}
          </span>
          {item && item.rate_multiplier !== undefined && <span className="obs-group-rate weir-digits">×{item.rate_multiplier}</span>}
          <ChevronsUpDown className="obs-combobox-chevron" aria-hidden />
        </button>
      </div>
      {open && (
        <GroupDialog
          title={source.subscriptionOnly ? "选择订阅分组" : source.privateOnly ? "选择私有分组" : "选择分组"}
          source={source}
          value={value}
          allowEmpty={clearable}
          multiple={multiple}
          activeOnly={multiple || Boolean(source.subscriptionOnly && !clearable)}
          finalFocus={trigger}
          onClose={() => setOpen(false)}
          onApply={ids => {
            clearError?.();
            onChange(ids);
            setOpen(false);
          }}
        />
      )}
    </>
  );
}

export function PlanSummary({items, label, empty = "未关联"}: {items: readonly Choice[]; label: string; empty?: string}) {
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  if (!items.length) return <span className="muted">{empty}</span>;
  const formatItem = (i: Choice) => (i.rate_multiplier !== undefined ? `${i.name} (×${i.rate_multiplier})` : i.name);
  const previewNames = items.slice(0, 6).map(formatItem).join(" · ") + (items.length > 6 ? ` 等 ${items.length} 个` : "");
  const single = items.length === 1 ? items[0] : undefined;
  return (
    <>
      <Tooltip content={previewNames} side="top">
        <Button ref={trigger} size="xs" variant="ghost" aria-haspopup="dialog" onClick={() => setOpen(true)}>
          {single ? (
            <span className="plan-summary-single">
              {single.platform && <PlatformMark platform={single.platform} colored />}
              <span className="plan-summary-name">{single.name}</span>
              {single.rate_multiplier !== undefined && <span className="obs-group-rate weir-digits">×{single.rate_multiplier}</span>}
            </span>
          ) : (
            `${items.length} 个${label}`
          )}
        </Button>
      </Tooltip>
      {open && (
        <Overlay open title={label} onClose={() => setOpen(false)} finalFocus={trigger}>
          <GroupCardGrid items={items} selected={[]} readOnly />
        </Overlay>
      )}
    </>
  );
}
