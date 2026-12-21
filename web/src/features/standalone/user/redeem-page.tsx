import {useMemo, useState} from "react";
import {api} from "@/lib/http";
import {date} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {useAction, useResource} from "@/lib/requests";
import {
  userRedeemCodeSchema,
  userRedeemHistorySchema,
  type UserRedeemCode,
} from "@/schemas/user";
import {
  Button,
  DataTable,
  EmptyState,
  ErrorLine,
  Field,
  Form,
  FormActions,
  Input,
  MaskedSecret,
  Resource,
  Status,
  toast,
  type Column,
} from "@/ui";
import {
  formatRedeemTypeLabel,
  formatUserError,
  formatUserStatusLabel,
} from "./logic";

function formatRedeemValue(item: UserRedeemCode): string {
  if (item.type === "balance") return moneyMicros(item.value_micros);
  if (item.type === "concurrency") return `+${item.quantity ?? 0} 并发`;
  if (item.type === "subscription") {
    return item.validity_days ? `${item.validity_days} 天` : String(item.quantity ?? 0);
  }
  return String(item.quantity ?? 0);
}

export function StandaloneUserRedeemPage() {
  const [code, setCode] = useState("");
  const [revision, setRevision] = useState(0);
  const action = useAction();

  const historyState = useResource(
    () => api("/user/redeem/history", userRedeemHistorySchema),
    "standalone-user-redeem-history",
    true,
    revision,
  );

  const columns = useMemo<Column<UserRedeemCode>[]>(() => [
    {
      id: "code_masked",
      title: "兑换码（掩码）",
      width: "primary",
      render: row => <MaskedSecret masked={row.code_masked} />,
    },
    {
      id: "type",
      title: "类型",
      width: "short",
      render: row => formatRedeemTypeLabel(row.type),
    },
    {
      id: "value",
      title: "面额 / 时长",
      width: "number",
      render: row => formatRedeemValue(row),
    },
    {
      id: "group",
      title: "绑定分组",
      width: "text",
      render: row => row.group?.name ?? "—",
    },
    {
      id: "status",
      title: "状态",
      width: "status",
      render: row => <Status value={row.status} label={formatUserStatusLabel(row.status)} />,
    },
    {
      id: "used_at",
      title: "兑换时间",
      width: "time",
      render: row => date(row.used_at ?? row.created_at),
    },
  ], []);

  const submitRedeem = () => {
    const trimmed = code.trim();
    if (!trimmed) return;
    void action.run(async () => {
      try {
        const result = await api("/user/redeem", userRedeemCodeSchema, "POST", {code: trimmed});
        setCode("");
        setRevision(v => v + 1);
        window.dispatchEvent(new Event("panel-session-updated"));
        toast(`兑换成功：${formatRedeemTypeLabel(result.type)} ${formatRedeemValue(result)}`, "success");
      } catch (err) {
        throw new Error(formatUserError(err));
      }
    });
  };

  return (
    <div className="fleet-page">
      <header className="fleet-page-head">
        <div className="fleet-page-titles">
          <h1>卡密兑换</h1>
          <p className="fleet-page-summary">
            输入兑换码为账户充值余额、并发或订阅；历史记录仅展示掩码。
          </p>
        </div>
      </header>

      <section className="fleet-card fleet-card-pad" aria-label="兑换卡密">
        <Form busy={action.busy} onSubmit={submitRedeem}>
          <Field label="兑换码">
            <Input
              value={code}
              onChange={e => setCode(e.currentTarget.value)}
              placeholder="请输入卡密兑换码"
              autoComplete="off"
              maxLength={128}
            />
          </Field>
          <ErrorLine value={action.error} />
          <FormActions>
            <Button type="submit" busy={action.busy} disabled={!code.trim()}>
              立即兑换
            </Button>
          </FormActions>
        </Form>
      </section>

      <section className="fleet-section" aria-label="兑换历史">
        <div className="fleet-sec-head">
          <h2>兑换历史</h2>
          {historyState?.value && (
            <span className="fleet-sec-hint">共 {historyState.value.items.length} 条记录</span>
          )}
        </div>
        <div className="fleet-card">
          <Resource state={historyState}>
            {data => (
              <DataTable
                columns={columns}
                rows={data.items}
                rowID={row => row.id}
                label="兑换历史"
                empty={<EmptyState title="暂无兑换记录" description="兑换成功的卡密会在此以掩码形式记录。" />}
              />
            )}
          </Resource>
        </div>
      </section>
    </div>
  );
}
