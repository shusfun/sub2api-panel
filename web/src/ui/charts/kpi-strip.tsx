import type {ReactNode} from "react";
import type {TelemetryTone} from "./telemetry";
import {Sparkline} from "./mini-charts";

export type KpiItem = {
  id: string;
  label: string;
  value: ReactNode;
  delta?: ReactNode;
  tone?: TelemetryTone;
  spark?: readonly number[];
  // 有 onClick 时整块渲染为按钮；actionLabel 说明跳转目标，供读屏使用。
  onClick?: () => void;
  actionLabel?: string;
};

function KpiSpark({values}: {values: readonly number[]}) {
  return <Sparkline className="weir-kpi-spark" values={values} width={91} height={29} showArea anchorZero />;
}

function KpiBody({item}: {item: KpiItem}) {
  return (
    <>
      <span className="weir-kpi-label">{item.label}</span>
      <span className="weir-kpi-value weir-digits">{item.value}</span>
      {item.delta !== undefined && <span className="weir-kpi-delta">{item.delta}</span>}
      {item.spark && <KpiSpark values={item.spark} />}
      {item.onClick && item.actionLabel && <span className="weir-kpi-hint">，{item.actionLabel}</span>}
    </>
  );
}

// 状态页 KPI 条：标签、大数字、变化说明，右侧带迷你趋势线。
// 用 ul/li + span，这样可点的项能合法地渲染成 button。
export function KpiStrip({items}: {items: readonly KpiItem[]}) {
  return (
    <ul className="weir-kpi-strip">
      {items.map(item => (
        <li key={item.id}>
          {item.onClick ? (
            <button type="button" className="weir-kpi" data-tone={item.tone} data-action="" onClick={item.onClick}>
              <KpiBody item={item} />
            </button>
          ) : (
            <div className="weir-kpi" data-tone={item.tone}>
              <KpiBody item={item} />
            </div>
          )}
        </li>
      ))}
    </ul>
  );
}
