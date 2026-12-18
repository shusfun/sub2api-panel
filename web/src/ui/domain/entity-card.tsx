import type {ReactNode} from "react";
import {EllipsisText} from "../primitives/tooltip";

export type EntityCardResult = {tone: "ok" | "bad"; text: string};

export function EntityResult({result, fallback}: {result?: EntityCardResult; fallback?: string}) {
  const text = result?.text ?? fallback ?? "";
  return (
    <div className="entity-card-result" data-tone={result?.tone} role={result?.tone === "bad" ? "alert" : "status"}>
      {text ? <EllipsisText text={text} /> : null}
    </div>
  );
}

// 内嵌微胶囊切换（配额/用量、今日/7d/30d 等局部视角切换），不抢工具栏主控件视觉权重。
export function MiniPills<T extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: T;
  options: readonly (readonly [T, ReactNode])[];
  onChange: (next: T) => void;
}) {
  return (
    <div className="entity-card-pills" role="group" aria-label={label} onClick={event => event.stopPropagation()}>
      {options.map(([optionValue, optionLabel]) => {
        const selected = optionValue === value;
        return (
          <button
            key={optionValue}
            type="button"
            aria-pressed={selected}
            data-selected={selected || undefined}
            className="entity-card-pill"
            onClick={() => onChange(optionValue)}
          >
            {optionLabel}
          </button>
        );
      })}
    </div>
  );
}
