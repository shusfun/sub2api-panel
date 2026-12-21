import {useEffect, useState} from "react";
import {ExternalLink, Play, Power, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {
  gatewayPluginAckSchema,
  gatewayPluginConfigSchema,
  gatewayPluginSchema,
  gatewayPluginStatusSchema,
  gatewayPluginTestSchema,
  gatewayPluginUISessionSchema,
} from "@/schemas";
import {useAction, useResource} from "@/lib/requests";
import {
  Badge, Button, ErrorLine, InlineStack, Input, InsetGroup, InsetRow,
  Overlay, RefreshButton, Resource, Stack, Status, StepUpDialog, Switch, toast,
} from "@/ui";
import {PLUGIN_SECRET_MASK, PluginConfigForm} from "./plugin-config-form";

export type GatewayPlugin = z.infer<typeof gatewayPluginSchema>;

type PendingAction =
  | {kind: "enable"}
  | {kind: "disable"}
  | {kind: "delete"}
  | {kind: "test"}
  | {kind: "save-config"};

function withSite(path: string, siteKey: string): string {
  return siteKey ? `${path}?site_key=${encodeURIComponent(siteKey)}` : path;
}

export function PluginDetailDrawer({
  plugin,
  siteKey,
  canWrite,
  isStandalone,
  onClose,
  onChanged,
}: {
  plugin: GatewayPlugin;
  siteKey: string;
  canWrite: boolean;
  isStandalone: boolean;
  onClose: () => void;
  onChanged: () => void;
}) {
  const [statusRev, setStatusRev] = useState(0);
  const [cfgRev, setCfgRev] = useState(0);
  const configState = useResource(
    () => api(withSite(`/admin/gateway-plugins/${plugin.id}/config`, siteKey), gatewayPluginConfigSchema),
    `gw-plugin-cfg:${siteKey}:${plugin.id}`,
    true,
    cfgRev,
  );
  const statusState = useResource(
    () => api(withSite(`/admin/gateway-plugins/${plugin.id}/status`, siteKey), gatewayPluginStatusSchema),
    `gw-plugin-status:${siteKey}:${plugin.id}`,
    true,
    statusRev,
  );

  const [draft, setDraft] = useState<Record<string, unknown>>({});
  const [rollout, setRollout] = useState(() => plugin.bindings[0]?.rollout_percent || 100);
  const [acceptUntested, setAcceptUntested] = useState(false);
  const [pending, setPending] = useState<PendingAction>();
  const [testResult, setTestResult] = useState<z.infer<typeof gatewayPluginTestSchema>>();
  const [uiURL, setUiURL] = useState<string>();
  const act = useAction();

  useEffect(() => {
    if (configState?.value?.config) {
      setDraft({...configState.value.config});
    }
  }, [configState?.value]);

  const execute = (totp: string) => {
    if (!pending) return;
    void act.run(async () => {
      if (pending.kind === "enable") {
        await api(withSite(`/admin/gateway-plugins/${plugin.id}/enable`, siteKey), gatewayPluginSchema, "POST", {
          totp,
          accept_untested: acceptUntested,
          rollout_percent: Math.max(0, Math.min(100, Math.round(rollout))),
        });
        toast(`已启用 ${plugin.name}`);
        onChanged();
      } else if (pending.kind === "disable") {
        await api(withSite(`/admin/gateway-plugins/${plugin.id}/disable`, siteKey), gatewayPluginSchema, "POST", {totp});
        toast(`已停用 ${plugin.name}`);
        onChanged();
      } else if (pending.kind === "delete") {
        await api(withSite(`/admin/gateway-plugins/${plugin.id}`, siteKey), gatewayPluginAckSchema, "DELETE", {totp});
        toast(`已卸载 ${plugin.name}`);
        setPending(undefined);
        onChanged();
        onClose();
        return;
      } else if (pending.kind === "test") {
        const res = await api(withSite(`/admin/gateway-plugins/${plugin.id}/test`, siteKey), gatewayPluginTestSchema, "POST", {totp});
        setTestResult(res);
        toast(res.success ? `测试通过（${res.latency_ms} ms）` : "测试未通过");
      } else if (pending.kind === "save-config") {
        const sensitiveSet = new Set(configState?.value?.sensitive_fields ?? []);
        const payload: Record<string, unknown> = {...draft};
        // Restore mask sentinel for untouched secret inputs so Gate keeps the local secret.
        for (const key of Object.keys(payload)) {
          if (sensitiveSet.has(key) && payload[key] === "" && configState?.value?.configured_fields.includes(key)) {
            payload[key] = PLUGIN_SECRET_MASK;
          }
        }
        await api(withSite(`/admin/gateway-plugins/${plugin.id}/config`, siteKey), gatewayPluginConfigSchema, "PUT", {
          totp,
          config: payload,
        });
        toast("已保存插件配置");
        setCfgRev(v => v + 1);
      }
      setPending(undefined);
    });
  };

  const openPluginUI = () => {
    void act.run(async () => {
      const res = await api(withSite(`/admin/gateway-plugins/${plugin.id}/ui-session`, siteKey), gatewayPluginUISessionSchema, "POST", {});
      setUiURL(res.url);
    });
  };

  const enabled = plugin.state === "enabled";

  return (
    <>
      <Overlay
        open
        drawer
        title={`${plugin.name} · v${plugin.version}`}
        busy={act.busy}
        onClose={onClose}
        footer={
          <InlineStack density="compact" wrap>
            {canWrite && (
              <>
                <Button variant="outline" disabled={act.busy} onClick={() => setPending({kind: "test"})}>
                  <Play aria-hidden />测试
                </Button>
                <Button
                  variant="outline"
                  disabled={act.busy}
                  onClick={() => setPending({kind: enabled ? "disable" : "enable"})}
                >
                  <Power aria-hidden />{enabled ? "停用" : "启用"}
                </Button>
                <Button variant="danger" disabled={act.busy} onClick={() => setPending({kind: "delete"})}>
                  <Trash2 aria-hidden />卸载
                </Button>
                <Button disabled={act.busy || !configState?.value} onClick={() => setPending({kind: "save-config"})}>
                  保存配置
                </Button>
              </>
            )}
            <Button variant="outline" onClick={onClose}>关闭</Button>
          </InlineStack>
        }
      >
        <Stack>
          <InsetGroup title="清单摘要">
            <InsetRow label="标识">{plugin.plugin_key}</InsetRow>
            <InsetRow label="作者">{plugin.author || "未知"}</InsetRow>
            <InsetRow label="签名">
              <Badge variant="soft" tone={plugin.signature_status === "trusted" ? "ok" : "warn"}>
                {plugin.signature_status === "trusted" ? "已信任签名" : "未签名"}
              </Badge>
            </InsetRow>
            <InsetRow label="兼容性">
              <Badge variant="soft" tone={plugin.compatibility.compatible ? (plugin.compatibility.tested ? "ok" : "warn") : "bad"}>
                {plugin.compatibility.message || plugin.compatibility.status}
              </Badge>
            </InsetRow>
            <InsetRow label="要求宿主版本">{plugin.manifest.requires.sub2api}</InsetRow>
          </InsetGroup>

          <InsetGroup title="运行状态">
            <InsetRow label="当前状态">
              <InlineStack density="compact">
                <Status
                  value={statusState?.value?.healthy ? "active" : enabled ? "error" : "disabled"}
                  label={statusState?.value?.message_summary || plugin.runtime_message || plugin.state}
                />
                <RefreshButton iconOnly size="xs" variant="ghost" label="刷新状态" onClick={() => setStatusRev(v => v + 1)} />
              </InlineStack>
            </InsetRow>
            {plugin.last_error && <InsetRow label="最近错误">{plugin.last_error}</InsetRow>}
            {testResult && (
              <InsetRow label="最近测试">
                <Badge variant="soft" tone={testResult.success ? "ok" : "bad"}>
                  {testResult.success ? "通过" : "失败"} · {testResult.latency_ms} ms
                </Badge>
                <span className="muted text-fine plugin-test-summary">{testResult.message_summary}</span>
              </InsetRow>
            )}
          </InsetGroup>

          {canWrite && !enabled && (
            <InsetGroup title="启用策略">
              <InsetRow label="灰度比例（0–100%）" vertical>
                <Input
                  aria-label="灰度比例"
                  type="number"
                  min={0}
                  max={100}
                  value={String(rollout)}
                  onChange={e => setRollout(Number(e.target.value))}
                />
              </InsetRow>
              {!plugin.compatibility.tested && (
                <InsetRow label="已知未在当前宿主版本测试，允许强行启用">
                  <Switch hideLabel label="确认接受未测试风险" checked={acceptUntested} onChange={setAcceptUntested} />
                </InsetRow>
              )}
            </InsetGroup>
          )}

          {plugin.manifest.has_ui && (
            <InsetGroup title="插件自定义界面">
              {isStandalone ? (
                <InsetRow label="沙箱隔离界面">
                  <Button size="xs" variant="outline" disabled={act.busy} onClick={openPluginUI}>
                    <ExternalLink aria-hidden />打开插件界面
                  </Button>
                </InsetRow>
              ) : (
                <InsetRow label="沙箱隔离界面" hint="插件自定义界面请在该站点的单站面板中打开" />
              )}
            </InsetGroup>
          )}

          <Resource state={configState}>
            {cfg => (
              <PluginConfigForm
                config={cfg.config}
                sensitiveFields={cfg.sensitive_fields}
                configuredFields={cfg.configured_fields}
                draft={draft}
                onChange={setDraft}
                disabled={!canWrite || act.busy}
              />
            )}
          </Resource>

          <ErrorLine value={act.error} />
        </Stack>
      </Overlay>

      {pending && (
        <StepUpDialog
          open
          critical={pending.kind === "delete"}
          title={
            pending.kind === "enable" ? "启用网关插件"
              : pending.kind === "disable" ? "停用网关插件"
              : pending.kind === "delete" ? "卸载网关插件"
              : pending.kind === "test" ? "测试网关插件"
              : "保存插件配置"
          }
          description={`插件：${plugin.name}`}
          actionLabel={pending.kind === "delete" ? "卸载" : "执行"}
          busy={act.busy}
          error={act.error}
          onClose={() => setPending(undefined)}
          onConfirm={({totp}) => execute(totp)}
        />
      )}

      {uiURL && (
        <Overlay open title={`${plugin.name} · 自定义界面`} onClose={() => setUiURL(undefined)}>
          <iframe
            title={`${plugin.name} 隔离界面`}
            src={uiURL}
            sandbox="allow-scripts allow-forms"
            referrerPolicy="no-referrer"
            className="plugin-ui-frame"
          />
        </Overlay>
      )}
    </>
  );
}
