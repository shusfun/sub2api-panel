import {useRef, useState, type MutableRefObject} from "react";
import {Badge, Button, FormGrid, FormSection, Input, InsetGroup, InsetRow, Select, Switch, type DirtyTracker} from "@/ui";
import {formatMicros, formatRateMicros} from "@/lib/money";
import type {FleetAccountDetail} from "@/schemas/fleet-supply";
import {hasRateMismatch, microsToEditableString} from "../supply/supply-helpers";
import {DirtyField} from "./command-status";

const DEFAULT_RULES = ["标准站 v4", "严格（全部透传）", "宽松（只透传 4xx）"];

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
  const ov = detail.overview;
  const rateInputRef = useRef<HTMLInputElement>(null);

  const origRate = microsToEditableString(dp.rate_micros);
  const origSync = Boolean(dp.rate_sync_enabled);
  const origConc = dp.concurrency_limit === null ? "" : String(dp.concurrency_limit);
  const origRpm = dp.rpm_limit === null ? "" : String(dp.rpm_limit);
  const origCool = dp.cooldown_429_sec === null ? "" : String(dp.cooldown_429_sec);
  const origRule = dp.error_passthrough_rule ?? DEFAULT_RULES[0];
  const origWindowQuota = microsToEditableString(dp.window_5h_quota_micros, 2);

  const [autoSync, setAutoSync] = useState(() =>
    typeof draftRef.current.rate_sync_enabled === "boolean" ? draftRef.current.rate_sync_enabled : origSync,
  );

  const mismatch = hasRateMismatch(dp.rate_micros, dp.upstream_rate_micros, detail.official);
  const officialDiff = detail.official && dp.effective_rate_micros !== null && dp.effective_rate_micros !== dp.rate_micros;
  const syncSupported = dp.rate_sync_supported ?? (dp.upstream_rate_micros !== null);
  const suggestedRateMicros = mismatch
    ? dp.upstream_rate_micros
    : officialDiff
      ? dp.effective_rate_micros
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
    ? `上游实际 ${formatRateMicros(dp.upstream_rate_micros)}，当前成本偏差需修正`
    : detail.official && dp.effective_rate_micros !== null
      ? `按月费 ${formatMicros(ov.monthly_fee_micros)} ÷ 本月标准价 ${formatMicros(ov.monthly_std_micros)}，实际有效 ${formatRateMicros(dp.effective_rate_micros)}`
      : dp.upstream_rate_micros !== null
        ? "与上游探测值一致"
        : "上游不是 Sub2API，请按实际价格填写";

  const ruleOptions = dp.error_passthrough_options.length ? dp.error_passthrough_options : DEFAULT_RULES;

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

      <FormSection title="分组与优先级" description="数字越小越优先；同优先级按权重轮询。">
        {dp.groups.length === 0 ? (
          <Badge variant="soft" tone="warn">当前未绑定任何分组</Badge>
        ) : (
          <InsetGroup title="所属分组">
            {dp.groups.map(grp => {
              const prioKey = `group_priority:${grp.group_id}`;
              const origPrio = String(grp.priority);
              return (
                <InsetRow key={String(grp.group_id)} label={grp.name} hint="数字越小越优先">
                  <div className="row-field">
                    <Input
                      name={prioKey}
                      type="number"
                      min={0}
                      max={999}
                      prefix="P"
                      defaultValue={origPrio}
                      disabled={!canWrite || busy}
                      aria-label={`${grp.name} 优先级`}
                      onChange={e => setField(prioKey, e.currentTarget.value, origPrio)}
                    />
                  </div>
                </InsetRow>
              );
            })}
          </InsetGroup>
        )}
      </FormSection>

      <FormSection title="限流与防封" description="控制打到这个上游的压力。">
        <FormGrid cols={2}>
          <DirtyField tracker={tracker} fieldKey="concurrency_limit" label="并发上限">
            <Input
              name="concurrency_limit"
              type="number"
              min={0}
              suffix="个"
              defaultValue={origConc}
              placeholder="未知"
              disabled={!canWrite || busy}
              onChange={e => setField("concurrency_limit", e.currentTarget.value, origConc)}
            />
          </DirtyField>

          <DirtyField tracker={tracker} fieldKey="rpm_limit" label="每分钟请求上限">
            <Input
              name="rpm_limit"
              type="number"
              min={0}
              suffix="次 / 分"
              defaultValue={origRpm}
              placeholder="未知"
              disabled={!canWrite || busy}
              onChange={e => setField("rpm_limit", e.currentTarget.value, origRpm)}
            />
          </DirtyField>

          <DirtyField tracker={tracker} fieldKey="cooldown_429_sec" label="429 后冷却">
            <Input
              name="cooldown_429_sec"
              type="number"
              min={0}
              suffix="秒"
              defaultValue={origCool}
              placeholder="未知"
              disabled={!canWrite || busy}
              onChange={e => setField("cooldown_429_sec", e.currentTarget.value, origCool)}
            />
          </DirtyField>

          <DirtyField tracker={tracker} fieldKey="error_passthrough_rule" label="错误透传规则">
            <Select
              name="error_passthrough_rule"
              defaultValue={origRule}
              disabled={!canWrite || busy}
              onChange={e => setField("error_passthrough_rule", e.target.value, origRule)}
            >
              {[...new Set([origRule, ...ruleOptions])].map(opt => (
                <option key={opt} value={opt}>{opt}</option>
              ))}
            </Select>
          </DirtyField>

          {detail.official && (
            <DirtyField
              tracker={tracker}
              fieldKey="window_5h_quota"
              label="5 小时窗口额度"
              hint="按标准价 × 账号倍率计入额度"
            >
              <Input
                name="window_5h_quota"
                prefix="$"
                suffix="标准价"
                defaultValue={origWindowQuota}
                placeholder="未知"
                disabled={!canWrite || busy}
                onChange={e => setField("window_5h_quota", e.currentTarget.value, origWindowQuota)}
              />
            </DirtyField>
          )}
        </FormGrid>
      </FormSection>
    </div>
  );
}
