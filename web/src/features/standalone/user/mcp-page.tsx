import {useMemo, useState} from "react";
import {api} from "@/lib/http";
import {date} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {
  userMCPConfigSchema,
  userMCPGrantsListSchema,
  userMCPRevokeSchema,
  type UserMCPGrant,
} from "@/schemas/user";
import {
  Badge,
  Button,
  ConfirmDialog,
  CopyValue,
  DataTable,
  EllipsisText,
  EmptyState,
  ErrorLine,
  Feedback,
  RefreshButton,
  Resource,
  Stack,
  Status,
  toast,
  type Column,
} from "@/ui";
import {formatUserError} from "./logic";
import {
  formatMCPGrantStatusLabel,
  formatMCPScopeLabel,
  getMCPGrantStatus,
} from "./mcp-logic";

const STATUS_TO_TONE = {
  active: "active",
  revoked: "revoked",
  invalidated: "inactive",
  expired: "expired",
} as const;

export function StandaloneUserMCPPage() {
  const [configRev, setConfigRev] = useState(0);
  const [grantsRev, setGrantsRev] = useState(0);
  const [revokeTarget, setRevokeTarget] = useState<UserMCPGrant | null>(null);
  const revokeAction = useAction();

  const configState = useResource(
    () => api("/user/mcp/config", userMCPConfigSchema),
    "standalone-user-mcp-config",
    true,
    configRev,
  );

  const grantsState = useResource(
    () => api("/user/mcp/grants", userMCPGrantsListSchema),
    "standalone-user-mcp-grants",
    true,
    grantsRev,
  );

  const columns = useMemo<Column<UserMCPGrant>[]>(() => [
    {
      id: "client_name",
      title: "客户端",
      width: "primary",
      render: row => (
        <Stack>
          <strong>{row.client_name || "未命名客户端"}</strong>
          <EllipsisText text={row.client_id} className="font-mono text-xs fleet-sec-hint" />
        </Stack>
      ),
    },
    {
      id: "scope",
      title: "范围与权限",
      width: "short",
      render: row => (
        <div className="flex items-center gap-2">
          <Badge variant="soft" tone={row.scope === "admin" ? "warn" : "neutral"}>
            {formatMCPScopeLabel(row.scope)}
          </Badge>
          <Badge variant="soft" tone={row.read_only ? "info" : "bad"}>
            {row.read_only ? "只读" : "读写"}
          </Badge>
        </div>
      ),
    },
    {
      id: "status",
      title: "状态",
      width: "status",
      render: row => {
        const key = getMCPGrantStatus(row);
        return <Status value={STATUS_TO_TONE[key]} label={formatMCPGrantStatusLabel(key)} />;
      },
    },
    {
      id: "last_used_at",
      title: "最近使用",
      width: "time",
      render: row => (row.last_used_at ? date(row.last_used_at) : "尚未使用"),
    },
    {
      id: "expires_at",
      title: "到期时间",
      width: "time",
      render: row => date(row.expires_at),
    },
    {
      id: "created_at",
      title: "授权时间",
      width: "time",
      render: row => date(row.created_at),
    },
    {
      id: "actions",
      title: "操作",
      width: "action",
      align: "end",
      render: row => (
        row.revoked_at ? (
          <span className="fleet-sec-hint">—</span>
        ) : (
          <Button
            size="sm"
            variant="danger-outline"
            disabled={revokeAction.busy}
            aria-label={`吊销 ${row.client_name || row.client_id}`}
            onClick={() => {
              revokeAction.clearError();
              setRevokeTarget(row);
            }}
          >
            吊销
          </Button>
        )
      ),
    },
  ], [revokeAction]);

  const confirmRevoke = () => {
    if (!revokeTarget) return;
    const target = revokeTarget;
    void revokeAction.run(async () => {
      try {
        await api(
          `/user/mcp/grants/${encodeURIComponent(target.id)}`,
          userMCPRevokeSchema,
          "DELETE",
        );
        setRevokeTarget(null);
        setGrantsRev(v => v + 1);
        toast(`已吊销 ${target.client_name || "MCP 客户端"} 的授权`, "success");
      } catch (err) {
        throw new Error(formatUserError(err));
      }
    });
  };

  return (
    <div className="fleet-page">
      <header className="fleet-page-head">
        <div className="fleet-page-titles">
          <h1>MCP 连接</h1>
          <p className="fleet-page-summary">
            通过 OAuth 2.1（PKCE S256）将支持 MCP 协议的 AI 工具安全连接到当前站点，并随时吊销已授权应用。
          </p>
        </div>
        <div className="fleet-page-actions">
          <RefreshButton
            label="刷新连接与授权"
            busy={Boolean(configState?.loading || grantsState?.loading)}
            onClick={() => {
              setConfigRev(v => v + 1);
              setGrantsRev(v => v + 1);
            }}
          />
        </div>
      </header>

      <section className="fleet-card fleet-card-pad" aria-label="MCP 连接配置">
        <Stack>
          <div>
            <h2>连接端点</h2>
            <p className="fleet-page-summary">
              在 MCP 客户端中填入以下 Streamable HTTP 端点地址，并按提示完成浏览器授权。
            </p>
          </div>
          <Resource state={configState}>
            {cfg => <CopyValue label="MCP 端点地址" value={cfg.resource} />}
          </Resource>
          {configState?.error && (
            <div className="flex flex-wrap items-center gap-3">
              <ErrorLine value={formatUserError(configState.error)} />
              <Button
                size="sm"
                variant="outline"
                disabled={Boolean(configState.loading)}
                onClick={() => setConfigRev(v => v + 1)}
              >
                重试
              </Button>
            </div>
          )}
          <Feedback tone="neutral">
            接入步骤：1. 复制上方端点地址并添加到 MCP 客户端；2. 在弹出的浏览器页面确认客户端名称、回调地址与读写范围；3. 授权完成后即可按所选权限调用工具。访问令牌不在此页面回显。
          </Feedback>
        </Stack>
      </section>

      <section className="fleet-card fleet-card-pad" aria-label="已授权应用">
        <Stack>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2>已授权应用</h2>
              <p className="fleet-page-summary">
                吊销后，对应客户端的访问令牌与刷新令牌将立即失效。
              </p>
            </div>
          </div>
          <Resource state={grantsState}>
            {data => (
              data.items.length === 0 ? (
                <EmptyState
                  title="暂无已授权的 MCP 客户端"
                  description="使用支持 MCP OAuth 的客户端连接上方端点后，授权记录会显示在这里。"
                />
              ) : (
                <DataTable
                  rows={data.items}
                  columns={columns}
                  rowID={row => row.id}
                  label="已授权的 MCP 客户端"
                />
              )
            )}
          </Resource>
        </Stack>
      </section>

      <ConfirmDialog
        open={Boolean(revokeTarget)}
        title="吊销 MCP 授权"
        description={`确定吊销「${revokeTarget?.client_name || revokeTarget?.client_id || ""}」的访问授权吗？吊销后该客户端需要重新授权才能继续访问。`}
        confirm="确认吊销"
        busy={revokeAction.busy}
        error={revokeAction.error}
        onClose={() => {
          if (!revokeAction.busy) {
            revokeAction.clearError();
            setRevokeTarget(null);
          }
        }}
        onConfirm={confirmRevoke}
      />
    </div>
  );
}
