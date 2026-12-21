import {useRef, useState, type MutableRefObject} from "react";
import {Badge, Button, FormGrid, FormSection, Input, InsetGroup, InsetRow, Switch, type DirtyTracker} from "@/ui";
import {formatRateMicros} from "@/lib/money";
import type {FleetAccountDetail} from "@/schemas/fleet-supply";
import {hasOfficialRateDeviation, microsToEditableString} from "../supply/supply-helpers";
import {DirtyField} from "./command-status";

export function AccountDispatchTab({
  detail,
  tracker,
  draftRef,
  canWrite,
  busy,
}: {
  detail: FleetAccountDetail;
  tracker: DirtyTracker;
  draftRef: MutableRefObject<Record<string, string | boolean>>;
  canWrite: boolean;
  busy: boolean;
}) {
  const dp = detail.dispatch;
  const mc = detail.model_compare;
  const ov = detail.overview;
  const rateInputRef = useRef<HTMLInputElement>(null);

  const origRate = microsToEditableString(mc.rate_micros);
  const origSync = Boolean(mc.rate_sync_enabled);
  const origConc = String(dp.concurrency);

  const [autoSync, setAutoSync] = useState(() =>
    typeof draftRef.current.rate_sync_enabled === "boolean" ? draftRef.current.rate_sync_enabled : origSync,
  );

  const mismatch = mc.mismatch;
  const officialDiff = hasOfficialRateDeviation(mc.rate_micros, mc.effective_rate_micros, ov.official);
  const syncSupported = mc.upstream_rate_micros !== null;
  const suggestedRateMicros = mismatch
    ? mc.upstream_rate_micros
    : officialDiff
      ? mc.effective_rate_micros
      : null;

  const setField = (key: string, nextVal: string, origVal: string) => {
    draftRef.current[key] = nextVal;
    tracker.set(key, nextVal, origVal);
  };

  const handleQuickFillRate = (targetMicros: number) => {
    const nextStr = microsToEditableString(targetMicros);
    if (rateInputRef.current) {
      rateInputRef.current.value = nextStr;
    }
    setField("rate", nextStr, origRate);
  };

  const rateHint = mismatch
    ? `上游实际 ${formatRateMicros(mc.upstream_rate_micros)}，当前成本偏差需修正`
    : ov.official && mc.effective_rate_micros !== null
      ? `官号实际有效倍率 ${formatRateMicros(mc.effective_rate_micros)}`
      : mc.upstream_rate_micros !== null
        ? "与上游探测值一致"
        : "上游不是 Sub2API，请按实际价格填写";

  return (
    <div className="stack">
      <FormSection
        title="成本倍率"
        description="利润按「实扣 − 标准价 × 账号倍率」计算，倍率不准利润就不准。"
      >
        <FormGrid cols={2}>
          <DirtyField tracker={tracker} fieldKey="rate" label="账号倍率" hint={rateHint}>
            <Input
              ref={rateInputRef}
              name="rate"
              prefix="×"
              defaultValue={origRate}
              placeholder="例如 0.1"
              disabled={!canWrite || busy}
              onChange={e => setField("rate", e.currentTarget.value, origRate)}
              endAddon={
                canWrite && suggestedRateMicros !== null ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={busy}
                    onClick={() => handleQuickFillRate(suggestedRateMicros)}
                  >
                    {mismatch
                      ? `改为上游 ${formatRateMicros(suggestedRateMicros)}`
                      : `改为实际 ${formatRateMicros(suggestedRateMicros)}`}
                  </Button>
                ) : undefined
              }
            />
          </DirtyField>

          <InsetGroup title="探测后自动同步">
            <InsetRow
              label={syncSupported ? "上游倍率变化时自动写回" : "上游不支持自动同步"}
              hint={autoSync && syncSupported ? "已开启自动同步" : "仅展示偏差提醒，由站长手动确认"}
            >
              <Switch
                hideLabel
                checked={autoSync}
                disabled={!canWrite || !syncSupported || busy}
                label="探测后自动同步倍率"
                onChange={next => {
                  setAutoSync(next);
                  draftRef.current.rate_sync_enabled = next;
                  tracker.set("rate_sync_enabled", String(next), String(origSync));
                }}
              />
            </InsetRow>
          </InsetGroup>
        </FormGrid>
      </FormSection>

      <FormSection title="所属分组" description="数字越小越优先；同优先级按权重轮询。">
        {dp.groups.length === 0 ? (
          <Badge variant="soft" tone="warn">当前未绑定任何分组</Badge>
        ) : (
          <InsetGroup title="已绑定分组">
            {dp.groups.map(groupName => (
              <InsetRow key={groupName} label={groupName}>
                <Badge variant="tag" className="weir-digits">P{dp.priority}</Badge>
              </InsetRow>
            ))}
          </InsetGroup>
        )}
      </FormSection>

      <FormSection title="调度参数" description="控制打到这个上游的压力。">
        <FormGrid cols={2}>
          <DirtyField tracker={tracker} fieldKey="concurrency_limit" label="并发上限">
            <Input
              name="concurrency_limit"
              type="number"
              min={0}
              suffix="个"
              defaultValue={origConc}
              disabled={!canWrite || busy}
              onChange={e => setField("concurrency_limit", e.currentTarget.value, origConc)}
            />
          </DirtyField>

          <InsetGroup title="当前状态">
            <InsetRow label="可调度">
              <Badge variant="soft" tone={dp.schedulable ? "ok" : "neutral"}>
                {dp.schedulable ? "启用" : "停用"}
              </Badge>
            </InsetRow>
          </InsetGroup>
        </FormGrid>
      </FormSection>
    </div>
  );
}
