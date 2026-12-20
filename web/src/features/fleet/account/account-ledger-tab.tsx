import type {MutableRefObject} from "react";
import {FormSection, InsetGroup, InsetRow, Panel, type DirtyTracker} from "@/ui";
import {formatMicros} from "@/lib/money";
import type {FleetAccountDetail} from "@/schemas/fleet-supply";
import {formatRunwayDays} from "../supply/supply-helpers";

export function AccountLedgerTab({
  detail,
}: {
  detail: FleetAccountDetail;
  tracker: DirtyTracker;
  draftRef: MutableRefObject<Record<string, string | boolean>>;
  canWrite: boolean;
  busy: boolean;
}) {
  const ledger = detail.ledger;

  if (detail.overview.official) {
    return (
      <Panel title="官号不接账本">
        <p className="muted">
          {ledger.monthly_fee_micros !== null
            ? `月费 ${formatMicros(ledger.monthly_fee_micros)} · 近 7 天成本 ${formatMicros(ledger.cost_7d_micros)}`
            : "官号按月费计成本，余额由 5 小时 / 7 天用量窗口代替。"}
        </p>
      </Panel>
    );
  }

  return (
    <FormSection title="上游账本" description="只用于看余额、可撑天数和对账，不参与利润计算。">
      <InsetGroup>
        <InsetRow
          label="余额"
          hint={ledger.runway_days === null ? "可撑天数未知" : formatRunwayDays(ledger.runway_days)}
        >
          <strong className="weir-digits">
            {ledger.balance_micros === null ? "未接账本" : formatMicros(ledger.balance_micros)}
          </strong>
        </InsetRow>
        <InsetRow label="近 7 天成本">
          <span className="weir-digits">{formatMicros(ledger.cost_7d_micros)}</span>
        </InsetRow>
        <InsetRow label="月费">
          <span className="weir-digits">
            {ledger.monthly_fee_micros === null ? "未知" : formatMicros(ledger.monthly_fee_micros)}
          </span>
        </InsetRow>
      </InsetGroup>
    </FormSection>
  );
}
