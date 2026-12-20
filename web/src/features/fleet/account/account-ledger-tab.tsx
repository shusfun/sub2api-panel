import {useState, type MutableRefObject} from "react";
import {Badge, FormSection, InsetGroup, InsetRow, Panel, Switch, type DirtyTracker} from "@/ui";
import {formatMicros} from "@/lib/money";
import type {FleetAccountDetail} from "@/schemas/fleet-supply";
import {formatRunwayDays} from "../supply/supply-helpers";

export function AccountLedgerTab({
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
  const ledger = detail.ledger;
  const origEnabled = Boolean(ledger.enabled);
  const [enabled, setEnabled] = useState(() =>
    typeof draftRef.current.ledger_enabled === "boolean" ? draftRef.current.ledger_enabled : origEnabled,
  );

  if (detail.official) {
    return (
      <Panel title="官号不接账本">
        <p className="muted">官号按月费计成本，余额由 5 小时 / 7 天用量窗口代替。</p>
      </Panel>
    );
  }

  return (
    <FormSection title="上游账本" description="只用于看余额、可撑天数和对账，不参与利润计算。">
      <InsetGroup>
        <InsetRow
          label="接入状态"
          hint={
            enabled
              ? (ledger.sample_interval_minutes ? `已接入 · 每 ${ledger.sample_interval_minutes} 分钟采样一次余额` : "已接入")
              : "未接入；开启后可查看余额、可撑天数并核对上游实际扣费。"
          }
        >
          <Switch
            checked={enabled}
            disabled={!canWrite || busy}
            label="上游账本接入开关"
            onChange={next => {
              setEnabled(next);
              draftRef.current.ledger_enabled = next;
              tracker.set("ledger_enabled", String(next), String(origEnabled));
            }}
          />
        </InsetRow>

        {enabled && (
          <>
            <InsetRow
              label="余额"
              hint={ledger.runway_days === null ? "可撑天数未知" : formatRunwayDays(ledger.runway_days)}
            >
              <strong className="weir-digits">{formatMicros(ledger.balance_micros)}</strong>
            </InsetRow>

            <InsetRow
              label="今日对账"
              hint={
                ledger.reconcile_note || (
                  ledger.today_actual_micros !== null || ledger.today_estimated_micros !== null
                    ? `上游实扣 ${formatMicros(ledger.today_actual_micros)} · 推算成本 ${formatMicros(ledger.today_estimated_micros)}`
                    : "暂无今日对账采样"
                )
              }
            >
              {ledger.reconciled === null ? (
                <Badge variant="tag">未知</Badge>
              ) : ledger.reconciled ? (
                <Badge variant="soft" tone="ok">一致</Badge>
              ) : (
                <Badge variant="soft" tone="warn">存在偏差</Badge>
              )}
            </InsetRow>
          </>
        )}
      </InsetGroup>
    </FormSection>
  );
}
