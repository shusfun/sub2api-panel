import {useEffect, useLayoutEffect, useRef, useState, type ReactNode} from "react";
import {ArrowLeft} from "lucide-react";
import {cn} from "cn";
import {Button} from "../primitives/button";
import {RefreshMorphIcon} from "../icons/icons";
import {InlineStack} from "../primitives/layout";

export type TabItem<Value extends string> = {
  value: Value;
  label: ReactNode;
  badge?: ReactNode;
};

export function Tabs<Value extends string>({
  label,
  value,
  items,
  className,
  onChange,
}: {
  label: string;
  value: Value;
  items: readonly TabItem<Value>[];
  className?: string;
  onChange: (next: Value) => void;
}) {
  const listRef = useRef<HTMLDivElement>(null);
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const [indicator, setIndicator] = useState<{left: number; width: number; ready: boolean}>({left: 0, width: 0, ready: false});

  const measure = () => {
    const activeIndex = items.findIndex(item => item.value === value);
    const el = activeIndex >= 0 ? refs.current[activeIndex] : null;
    if (!el) return;
    const inset = 8;
    const width = Math.max(12, el.offsetWidth - inset * 2);
    const left = el.offsetLeft + inset;
    setIndicator(prev => (prev.left === left && prev.width === width && prev.ready ? prev : {left, width, ready: true}));
  };

  useLayoutEffect(() => {
    measure();
  }, [value, items.length]);

  useEffect(() => {
    const list = listRef.current;
    if (!list || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(list);
    for (const el of refs.current) {
      if (el) observer.observe(el);
    }
    return () => observer.disconnect();
  }, [value, items.length]);

  return (
    <div ref={listRef} role="tablist" aria-label={label} className={cn("weir-tabs", indicator.ready && "has-indicator", className)}>
      {indicator.ready && (
        <span
          className="weir-tabs-indicator"
          aria-hidden
          style={{transform: `translateX(${indicator.left}px)`, width: `${indicator.width}px`}}
        />
      )}
      {items.map((item, index) => {
        const active = item.value === value;
        return (
          <button
            key={item.value}
            ref={el => { refs.current[index] = el; }}
            type="button"
            role="tab"
            aria-selected={active}
            tabIndex={active ? 0 : -1}
            className="weir-tab"
            onClick={() => onChange(item.value)}
            onKeyDown={e => {
              if (!["ArrowRight", "ArrowLeft", "Home", "End"].includes(e.key)) return;
              e.preventDefault();
              const nextIdx =
                e.key === "Home"
                  ? 0
                  : e.key === "End"
                    ? items.length - 1
                    : (index + (e.key === "ArrowRight" ? 1 : -1) + items.length) % items.length;
              const target = items[nextIdx];
              if (target) {
                onChange(target.value);
                refs.current[nextIdx]?.focus();
              }
            }}
          >
            <span>{item.label}</span>
            {item.badge}
          </button>
        );
      })}
    </div>
  );
}

export function DetailHeader({
  backLabel = "返回列表",
  title,
  badges,
  actions,
  onBack,
}: {
  backLabel?: string;
  title: ReactNode;
  badges?: ReactNode;
  actions?: ReactNode;
  onBack: () => void;
}) {
  return (
    <header className="weir-detail-header">
      <div className="weir-detail-title-row">
        <Button type="button" size="sm" variant="ghost" onClick={onBack}>
          <ArrowLeft aria-hidden />{backLabel}
        </Button>
        <h2>{title}</h2>
        {badges}
      </div>
      {actions && <InlineStack wrap>{actions}</InlineStack>}
    </header>
  );
}

export function RefreshButton({
  busy,
  disabled,
  label = "刷新",
  iconOnly = false,
  size = "sm",
  variant = "outline",
  onClick,
}: {
  busy?: boolean;
  disabled?: boolean;
  label?: string;
  iconOnly?: boolean;
  size?: "default" | "xs" | "sm";
  variant?: "outline" | "ghost";
  onClick: () => void;
}) {
  return (
    <Button
      type="button"
      size={iconOnly ? (size === "default" ? "icon" : `icon-${size}`) : size}
      variant={variant}
      busy={busy}
      disabled={disabled}
      title={iconOnly ? label : undefined}
      aria-label={iconOnly ? label : undefined}
      onClick={onClick}
    >
      <RefreshMorphIcon />
      {!iconOnly && <span>{label}</span>}
    </Button>
  );
}
