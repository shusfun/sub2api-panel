import {cn} from "cn";
import {compactTokens, date} from "@/lib/format";
import {Tooltip} from "../primitives/tooltip";

export type SparkBarVerdict = "ok" | "degraded" | "failed" | "skipped_idle" | "running" | "empty";

export type SparkBarSlot = {
  id: number;
  verdict: SparkBarVerdict;
  trigger?: string;
  model?: string;
  duration_ms?: number;
  tokens?: number;
  created_at?: string;
  summary?: string;
  reply_excerpt?: string;
};

const verdictNames: Record<SparkBarVerdict, string> = {
  ok: "不降智",
  degraded: "降智需关注",
  failed: "检测失败（不计入比率）",
  skipped_idle: "低峰免检（0 Token）",
  running: "检测中",
  empty: "暂无记录",
};

export function QualitySparkBars({
  bars,
  total = 60,
  captionLeft = "最近 60 次检测",
  onSelect,
  className,
}: {
  bars: readonly SparkBarSlot[];
  total?: number;
  captionLeft?: string;
  onSelect?: (id: number) => void;
  className?: string;
}) {
  const trimmed = bars.slice(-total);
  const padCount = Math.max(0, total - trimmed.length);
  const slots: SparkBarSlot[] = [
    ...Array.from({length: padCount}, (_, i) => ({id: -(i + 1), verdict: "empty" as const})),
    ...trimmed,
  ];
  const firstAt = trimmed[0]?.created_at;
  const lastAt = trimmed[trimmed.length - 1]?.created_at;

  return (
    <div className={cn("swift-qbars", className)}>
      <div className="swift-qbars-cap">
        <span>{captionLeft}</span>
        <span className="weir-digits">{trimmed.length} 条记录</span>
      </div>
      <div className="swift-qbars-track" role="list" aria-label={captionLeft}>
        {slots.map(slot => {
          const interactive = slot.id > 0 && slot.verdict !== "empty" && Boolean(onSelect);
          const tipParts = [verdictNames[slot.verdict]];
          if (slot.duration_ms && slot.duration_ms > 0) tipParts.push(`${(slot.duration_ms / 1000).toFixed(1)}s`);
          if (slot.created_at) tipParts.push(date(slot.created_at));
          if (slot.summary) tipParts.push(slot.summary);
          const tip = tipParts.join(" · ");
          if (!interactive) {
            return <span key={slot.id} role="listitem" className="swift-qbar-slot" data-verdict={slot.verdict} aria-label={tip} />;
          }
          const tipNode = (
            <div className="swift-qbar-tip">
              <div className="swift-qbar-tip-head">
                <strong>{verdictNames[slot.verdict]}</strong>
                {slot.created_at && <span className="weir-digits">{date(slot.created_at)}</span>}
              </div>
              <div className="swift-qbar-tip-meta weir-digits">
                {slot.model && <span>{slot.model}</span>}
                {slot.duration_ms && slot.duration_ms > 0 ? <span>{(slot.duration_ms / 1000).toFixed(1)}s</span> : null}
                {slot.tokens && slot.tokens > 0 ? <span>{compactTokens(slot.tokens)} tok</span> : null}
              </div>
              {slot.summary && <div className="swift-qbar-tip-summary">{slot.summary}</div>}
              <div className="swift-qbar-tip-hint">点击查看完整模型回答</div>
            </div>
          );
          return (
            <Tooltip key={slot.id} content={tipNode}>
              <button
                type="button"
                className="swift-qbar-slot"
                data-verdict={slot.verdict}
                aria-label={tip}
                onClick={() => onSelect?.(slot.id)}
              />
            </Tooltip>
          );
        })}
      </div>
      {(firstAt || lastAt) && (
        <div className="swift-qbars-axis">
          <span>{firstAt ? date(firstAt) : ""}</span>
          <span>{lastAt ? date(lastAt) : ""}</span>
        </div>
      )}
    </div>
  );
}
