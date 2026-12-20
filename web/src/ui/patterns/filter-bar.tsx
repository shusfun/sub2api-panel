import {Children, isValidElement, type CSSProperties, type ReactNode} from "react";
import {RotateCcw, Search, X} from "lucide-react";
import {cn} from "cn";

/** 按字符宽度估算占位符所需 em 数，防止搜索框在 flex 布局下被压缩到截断 placeholder。 */
export function estimatePlaceholderEm(text: string): number {
  let total = 0;
  for (const ch of text) {
    if (/\s/.test(ch)) total += 0.35;
    else if (/[\u2e80-\u9fff\uff00-\uffef]/.test(ch)) total += 1.02;
    else if (/[A-ZMW]/.test(ch)) total += 0.72;
    else total += 0.58;
  }
  return Math.ceil(total * 10) / 10;
}

export function FilterBar({
  sticky = false,
  className,
  trailing,
  children,
}: {
  sticky?: boolean;
  className?: string;
  /** 固定在首行右侧的视图切换或主操作，筛选项换行时不会掉到第二行。 */
  trailing?: ReactNode;
  children: ReactNode;
}) {
  const hasExplicitRows = Children.toArray(children).some(
    child => isValidElement<{className?: string}>(child) && typeof child.props.className === "string" && child.props.className.includes("obs-filter-row"),
  );
  if (hasExplicitRows) {
    return (
      <div className={cn("obs-filter-bar", sticky && "obs-filter-bar-sticky", className)}>
        {children}
      </div>
    );
  }
  return (
    <div className={cn("obs-filter-bar obs-filter-bar-inline", sticky && "obs-filter-bar-sticky", className)}>
      <div className="obs-filter-controls">{children}</div>
      {trailing !== undefined && <div className="obs-filter-trailing">{trailing}</div>}
    </div>
  );
}

// 筛选栏里的选择器槽位：统一宽度，页面不写尺寸。
export function FilterSlot({children}: {children: ReactNode}) {
  return <div className="obs-filter-slot">{children}</div>;
}

export function SearchInput({
  value,
  onChange,
  placeholder = "搜索…",
  ariaLabel = "搜索",
  className,
}: {
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  ariaLabel?: string;
  className?: string;
}) {
  const placeholderEm = estimatePlaceholderEm(placeholder);
  const style = placeholderEm > 0
    ? ({"--obs-search-placeholder-width": `${placeholderEm}em`} as CSSProperties)
    : undefined;
  return (
    <div className={cn("obs-search-input", className)} data-empty={!value || undefined} style={style}>
      <Search className="obs-search-icon" aria-hidden />
      <input
        type="search"
        className="weir-input weir-field-control obs-search-control w-full"
        value={value}
        placeholder={placeholder}
        aria-label={ariaLabel}
        maxLength={100}
        onChange={event => onChange(event.target.value)}
      />
      {value && (
        <button
          type="button"
          className="obs-search-clear"
          aria-label="清空搜索"
          title="清空搜索"
          onClick={() => onChange("")}
        >
          <X aria-hidden />
        </button>
      )}
    </div>
  );
}

export type FilterChip = {
  id: string;
  label: string;
  value: string;
  onRemove: () => void;
};

export function FilterChips({
  chips,
  onReset,
}: {
  chips: readonly FilterChip[];
  onReset?: () => void;
}) {
  if (!chips.length) return null;
  return (
    <div className="obs-filter-chips" aria-label="当前筛选条件">
      {chips.map(chip => (
        <span key={chip.id} className="obs-chip">
          <span className="obs-chip-key">{chip.label}</span>
          <strong className="obs-chip-val" title={chip.value}>{chip.value}</strong>
          <button
            type="button"
            className="obs-chip-remove"
            aria-label={`移除筛选 ${chip.label}: ${chip.value}`}
            onClick={chip.onRemove}
          >
            <X aria-hidden />
          </button>
        </span>
      ))}
      {onReset && chips.length > 1 && (
        <button type="button" className="obs-chip-reset" onClick={onReset}>
          <RotateCcw aria-hidden />重置筛选
        </button>
      )}
    </div>
  );
}

export function QuickPills<Value extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: Value;
  options: readonly {value: Value; label: string; tone?: "neutral" | "muted" | "ok" | "warn" | "bad"}[];
  onChange: (value: Value) => void;
}) {
  return (
    <div className="obs-quick-pills" role="group" aria-label={label}>
      {options.map(item => (
        <button
          key={item.value}
          type="button"
          className={cn("obs-pill-btn", value === item.value && "is-selected")}
          data-tone={item.tone ?? "neutral"}
          aria-pressed={value === item.value}
          onClick={() => onChange(item.value)}
        >
          {item.tone && item.tone !== "neutral" && <i className="obs-pill-dot" aria-hidden />}
          <span>{item.label}</span>
        </button>
      ))}
    </div>
  );
}
