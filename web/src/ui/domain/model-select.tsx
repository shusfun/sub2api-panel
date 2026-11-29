import {useEffect, useMemo, useRef, useState, type KeyboardEvent} from "react";
import {Popover} from "@base-ui/react/popover";
import {Check, ChevronsUpDown, Cpu, Plus, Search, X} from "lucide-react";
import {cn} from "cn";
import {Button} from "../primitives/button";
import {useFieldControl} from "../patterns/field";
import {selectTriggerClass, type SelectOption} from "../patterns/combobox";
import {PlatformMark, platformLabel} from "./entity";

const MODEL_POPOVER_OFFSET = 5;

export type ModelCatalog = {
  options?: readonly SelectOption[];
  loading?: boolean;
  error?: string;
};

export function modelOptions(ids: readonly string[]): SelectOption[] {
  return ids.map(id => ({value: id, label: id}));
}

/** 按模型 ID 前缀/关键词归类到平台注册表 ID，用于官方 Logo 展示与分组。 */
export function inferModelPlatform(modelID: string): string {
  const s = modelID.trim().toLowerCase();
  if (!s) return "other";
  if (s.includes("claude") || s.startsWith("anthropic")) return "anthropic";
  if (
    s.startsWith("gpt-") || s.startsWith("chatgpt") || s.startsWith("codex") ||
    /^o[134]($|[-_])/.test(s) || s.startsWith("dall-e") || s.startsWith("whisper") ||
    s.startsWith("tts-") || s.startsWith("text-embedding") || s.startsWith("openai")
  ) return "openai";
  if (s.includes("gemini") || s.startsWith("imagen") || s.startsWith("veo") || s.startsWith("gemma")) return "gemini";
  if (s.includes("grok") || s.startsWith("xai")) return "xai";
  if (s.includes("deepseek")) return "deepseek";
  if (s.includes("qwen") || s.startsWith("qwq") || s.startsWith("wanx")) return "qwen";
  if (s.startsWith("glm") || s.includes("chatglm") || s.startsWith("cogview")) return "zhipu";
  if (s.includes("moonshot") || s.includes("kimi")) return "moonshot";
  if (s.includes("minimax") || s.startsWith("abab")) return "minimax";
  if (s.includes("doubao") || s.startsWith("ep-")) return "doubao";
  if (s.includes("mistral") || s.includes("mixtral") || s.includes("codestral")) return "mistral";
  if (s.includes("llama")) return "meta";
  if (s.includes("antigravity")) return "antigravity";
  return "other";
}

function vendorDisplayName(platform: string) {
  return platform === "other" ? "其他模型" : platformLabel(platform);
}

function VendorIcon({platform}: {platform: string}) {
  if (platform === "other") return <Cpu className="weir-model-fallback-icon" aria-hidden />;
  return <PlatformMark platform={platform} colored className="weir-model-mark" />;
}

type ModelPickerProps = {
  label: string;
  placeholder: string;
  catalog: ModelCatalog;
  allowCustom?: boolean;
};

interface ModelGroup {
  platform: string;
  label: string;
  items: SelectOption[];
}

function GroupedModelPopover({
  label,
  placeholder,
  catalog,
  allowCustom,
  mode,
  selectedValues,
  onSelectSingle,
  onToggleMulti,
  onSetMulti,
}: ModelPickerProps & {
  mode: "single" | "multi";
  selectedValues: readonly string[];
  onSelectSingle?: (id: string) => void;
  onToggleMulti?: (id: string) => void;
  onSetMulti?: (ids: string[]) => void;
}) {
  const {attributes, clearError} = useFieldControl({"aria-label": label});
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [activeVendor, setActiveVendor] = useState("all");
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    setQuery("");
    setActiveVendor("all");
    const frame = requestAnimationFrame(() => inputRef.current?.focus());
    return () => cancelAnimationFrame(frame);
  }, [open]);

  const selectedSet = useMemo(() => new Set(selectedValues), [selectedValues]);

  const allOptions = useMemo(() => {
    const seen = new Set<string>();
    const list: SelectOption[] = [];
    for (const item of catalog.options ?? []) {
      const id = item.value.trim();
      if (!id || seen.has(id)) continue;
      seen.add(id);
      list.push(item);
    }
    for (const id of selectedValues) {
      if (id && !seen.has(id)) {
        seen.add(id);
        list.unshift({value: id, label: id});
      }
    }
    return list;
  }, [catalog.options, selectedValues]);

  const vendorCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const item of allOptions) {
      const p = inferModelPlatform(item.value);
      counts.set(p, (counts.get(p) ?? 0) + 1);
    }
    return [...counts.entries()].sort((a, b) => {
      if (a[0] === "other") return 1;
      if (b[0] === "other") return -1;
      return b[1] - a[1] || a[0].localeCompare(b[0]);
    });
  }, [allOptions]);

  const trimmed = query.trim();
  const groups = useMemo<ModelGroup[]>(() => {
    const needle = trimmed.toLowerCase();
    const bucket = new Map<string, SelectOption[]>();
    for (const item of allOptions) {
      const p = inferModelPlatform(item.value);
      if (activeVendor !== "all" && p !== activeVendor) continue;
      if (needle) {
        const vendor = vendorDisplayName(p).toLowerCase();
        const hay = `${item.value} ${item.label} ${item.meta ?? ""} ${p} ${vendor}`.toLowerCase();
        if (!hay.includes(needle)) continue;
      }
      const arr = bucket.get(p);
      if (arr) arr.push(item);
      else bucket.set(p, [item]);
    }
    return [...bucket.entries()]
      .sort((a, b) => {
        if (a[0] === "other") return 1;
        if (b[0] === "other") return -1;
        return b[1].length - a[1].length || a[0].localeCompare(b[0]);
      })
      .map(([platform, items]) => ({platform, label: vendorDisplayName(platform), items}));
  }, [activeVendor, allOptions, trimmed]);

  const exactExists = trimmed !== "" && allOptions.some(item => item.value === trimmed);
  const canUseCustom = Boolean(allowCustom && trimmed && !exactExists);
  const status = catalog.loading ? "正在读取候选模型…" : catalog.error;

  const commitCustom = () => {
    if (!canUseCustom) return;
    clearError?.();
    if (mode === "single") {
      onSelectSingle?.(trimmed);
      setOpen(false);
    } else {
      onToggleMulti?.(trimmed);
      setQuery("");
    }
  };

  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key !== "Enter") return;
    e.preventDefault();
    if (canUseCustom && groups.length === 0) {
      commitCustom();
      return;
    }
    const first = groups[0]?.items[0];
    if (first) {
      clearError?.();
      if (mode === "single") {
        onSelectSingle?.(first.value);
        setOpen(false);
      } else {
        onToggleMulti?.(first.value);
      }
    } else if (canUseCustom) {
      commitCustom();
    }
  };

  const singleValue = mode === "single" ? (selectedValues[0] ?? "") : "";
  const singlePlatform = singleValue ? inferModelPlatform(singleValue) : "";

  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger
        type="button"
        {...attributes}
        className={cn(selectTriggerClass, "weir-model-trigger", open && "is-open")}
      >
        <span className="weir-model-trigger-main">
          {mode === "single" ? (
            singleValue ? (
              <>
                <VendorIcon platform={singlePlatform} />
                <span className="weir-model-trigger-value code-mono">{singleValue}</span>
              </>
            ) : (
              <span className="muted">{placeholder}</span>
            )
          ) : selectedValues.length > 0 ? (
            <span className="weir-model-trigger-value">已选 {selectedValues.length} 个模型 · 点击继续勾选</span>
          ) : (
            <span className="muted">{placeholder}</span>
          )}
        </span>
        <span className="weir-model-trigger-end">
          {mode === "single" && singleValue && (
            <span
              role="button"
              tabIndex={-1}
              aria-label={`清空${label}`}
              className="obs-combobox-clear"
              onClick={e => {
                e.stopPropagation();
                clearError?.();
                onSelectSingle?.("");
              }}
            >
              <X aria-hidden />
            </span>
          )}
          <ChevronsUpDown className="obs-combobox-chevron" aria-hidden />
        </span>
      </Popover.Trigger>

      <Popover.Portal>
        <Popover.Positioner sideOffset={MODEL_POPOVER_OFFSET} align="start" collisionPadding={12} className="weir-popover-positioner">
          <Popover.Popup className="obs-popover weir-model-popover" aria-label={label}>
            <div className="weir-model-search">
              <Search className="weir-model-search-icon" aria-hidden />
              <input
                ref={inputRef}
                type="text"
                className="weir-model-search-input"
                value={query}
                onChange={e => setQuery(e.target.value)}
                onKeyDown={handleKeyDown}
                placeholder={allowCustom ? "搜索模型/厂商，或输入自定义模型 ID…" : "搜索模型名称、厂商或 ID…"}
                aria-label="搜索模型"
              />
              {query && (
                <button type="button" className="weir-model-search-clear" aria-label="清空搜索" onClick={() => setQuery("")}>
                  <X aria-hidden />
                </button>
              )}
            </div>

            {vendorCounts.length > 1 && (
              <div className="weir-model-vendors" role="tablist" aria-label="按厂商筛选模型">
                <button
                  type="button"
                  role="tab"
                  aria-selected={activeVendor === "all"}
                  className={cn("weir-model-vendor-pill", activeVendor === "all" && "is-active")}
                  onClick={() => setActiveVendor("all")}
                >
                  全部 <span className="weir-model-vendor-count">{allOptions.length}</span>
                </button>
                {vendorCounts.map(([plat, total]) => (
                  <button
                    key={plat}
                    type="button"
                    role="tab"
                    aria-selected={activeVendor === plat}
                    className={cn("weir-model-vendor-pill", activeVendor === plat && "is-active")}
                    onClick={() => setActiveVendor(plat)}
                  >
                    <VendorIcon platform={plat} />
                    <span>{vendorDisplayName(plat)}</span>
                    <span className="weir-model-vendor-count">{total}</span>
                  </button>
                ))}
              </div>
            )}

            <div className="weir-model-list" role="listbox" aria-multiselectable={mode === "multi"}>
              {status && <div className="weir-model-status muted text-fine">{status}</div>}

              {canUseCustom && (
                <button type="button" className="weir-model-option is-custom" onClick={commitCustom}>
                  <Plus className="weir-model-fallback-icon" aria-hidden />
                  <span className="weir-model-option-id code-mono">使用自定义模型：{trimmed}</span>
                </button>
              )}

              {groups.length === 0 && !canUseCustom && !status && (
                <div className="weir-model-empty muted text-fine">暂无匹配模型</div>
              )}

              {groups.map(group => {
                const groupSelectedCount = group.items.filter(item => selectedSet.has(item.value)).length;
                const allGroupSelected = group.items.length > 0 && groupSelectedCount === group.items.length;
                return (
                  <div key={group.platform} className="weir-model-group">
                    <div className="weir-model-group-head">
                      <span className="weir-model-group-title">
                        <VendorIcon platform={group.platform} />
                        <span>{group.label}</span>
                        <span className="weir-model-vendor-count">{group.items.length}</span>
                      </span>
                      {mode === "multi" && onSetMulti && (
                        <button
                          type="button"
                          className="weir-model-group-toggle"
                          onClick={() => {
                            clearError?.();
                            if (allGroupSelected) {
                              const removeSet = new Set(group.items.map(i => i.value));
                              onSetMulti(selectedValues.filter(id => !removeSet.has(id)));
                            } else {
                              const next = [...selectedValues];
                              for (const item of group.items) {
                                if (!selectedSet.has(item.value)) next.push(item.value);
                              }
                              onSetMulti(next);
                            }
                          }}
                        >
                          {allGroupSelected ? "取消本组" : "全选本组"}
                        </button>
                      )}
                    </div>
                    <div className="weir-model-group-items">
                      {group.items.map(item => {
                        const checked = selectedSet.has(item.value);
                        return (
                          <button
                            key={item.value}
                            type="button"
                            role="option"
                            aria-selected={checked}
                            className={cn("weir-model-option", checked && "is-selected")}
                            onClick={() => {
                              clearError?.();
                              if (mode === "single") {
                                onSelectSingle?.(item.value);
                                setOpen(false);
                              } else {
                                onToggleMulti?.(item.value);
                              }
                            }}
                          >
                            <span className="weir-model-option-main">
                              <span className="weir-model-option-id code-mono">{item.label || item.value}</span>
                              {item.meta && <span className="weir-model-option-meta muted">{item.meta}</span>}
                            </span>
                            {checked && <Check className="weir-model-check" aria-hidden />}
                          </button>
                        );
                      })}
                    </div>
                  </div>
                );
              })}
            </div>

            {mode === "multi" && (
              <div className="weir-model-footer">
                <span className="text-fine muted">已选 {selectedValues.length} 个模型</span>
                <div className="weir-model-footer-actions">
                  {selectedValues.length > 0 && onSetMulti && (
                    <Button type="button" size="xs" variant="ghost" onClick={() => onSetMulti([])}>清空</Button>
                  )}
                  <Button type="button" size="xs" variant="default" onClick={() => setOpen(false)}>完成</Button>
                </div>
              </div>
            )}
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}

export function ModelSelect({
  value,
  onChange,
  ...props
}: ModelPickerProps & {value: string; onChange: (id: string) => void}) {
  return (
    <GroupedModelPopover
      {...props}
      mode="single"
      selectedValues={value ? [value] : []}
      onSelectSingle={onChange}
    />
  );
}

export function MultiModelSelect({
  value,
  onChange,
  ...props
}: ModelPickerProps & {
  value: readonly string[];
  onChange: (ids: string[]) => void;
}) {
  return (
    <div className="model-multi" role="group" aria-label={props.label}>
      {value.length > 0 && (
        <div className="model-chips">
          {value.map(id => {
            const plat = inferModelPlatform(id);
            return (
              <div className="model-chip" key={id}>
                <VendorIcon platform={plat} />
                <span className="model-chip-label code-mono">{id}</span>
                <Button
                  size="icon-xs"
                  variant="ghost"
                  title="移除模型"
                  aria-label={"移除模型 " + id}
                  onClick={() => onChange(value.filter(model => model !== id))}
                >
                  <X aria-hidden />
                </Button>
              </div>
            );
          })}
        </div>
      )}
      <GroupedModelPopover
        {...props}
        mode="multi"
        selectedValues={value}
        onToggleMulti={id => onChange(value.includes(id) ? value.filter(m => m !== id) : [...value, id])}
        onSetMulti={onChange}
      />
    </div>
  );
}
