import {Badge, Button, EmptyState, InsetGroup, InsetRow, Toolbar} from "@/ui";
import {formatRateMicros} from "@/lib/money";
import type {FleetAccountDetail} from "@/schemas/fleet-supply";

export function AccountModelsTab({
  detail,
  canWrite,
  busy,
  onSyncModels,
}: {
  detail: FleetAccountDetail;
  canWrite: boolean;
  busy: boolean;
  onSyncModels: (payload?: {mode?: "compare" | "sync" | "remove" | "allow"; model?: string}) => void;
}) {
  const mc = detail.model_compare;
  return (
    <div className="stack">
      <Toolbar>
        <span className="muted">对比本地账号倍率与上游计费探测值</span>
        <div className="flex-1" />
        <Button size="sm" variant="outline" disabled={!canWrite || busy} onClick={() => onSyncModels({mode: "compare"})}>
          重新比对
        </Button>
        <Button size="sm" disabled={!canWrite || busy} onClick={() => onSyncModels({mode: "sync"})}>
          按上游同步映射
        </Button>
      </Toolbar>

      <InsetGroup title="倍率对齐摘要">
        <InsetRow label="本地账号倍率">
          <span className="weir-digits">{formatRateMicros(mc.rate_micros)}</span>
        </InsetRow>
        <InsetRow label="上游探测倍率">
          <span className="weir-digits">{formatRateMicros(mc.upstream_rate_micros)}</span>
        </InsetRow>
        <InsetRow label="官号有效倍率">
          <span className="weir-digits">{formatRateMicros(mc.effective_rate_micros)}</span>
        </InsetRow>
        <InsetRow label="自动同步">
          <Badge variant="soft" tone={mc.rate_sync_enabled ? "ok" : "neutral"}>
            {mc.rate_sync_enabled ? "已开启" : "未开启"}
          </Badge>
        </InsetRow>
        <InsetRow label="偏差状态">
          <Badge variant="soft" tone={mc.mismatch ? "warn" : "ok"}>
            {mc.mismatch ? "与上游不一致" : "一致"}
          </Badge>
        </InsetRow>
      </InsetGroup>

      <EmptyState
        title="暂未同步模型清单明细"
        description="点击「重新比对」由站点 Gate 读取上游 /v1/models 后展示模型差异。"
      />
    </div>
  );
}
