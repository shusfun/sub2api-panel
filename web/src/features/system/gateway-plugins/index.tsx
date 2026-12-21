import {useState} from "react";
import {Settings2, Upload} from "lucide-react";
import {api} from "@/lib/http";
import {gatewayPluginListSchema} from "@/schemas";
import {useResource} from "@/lib/requests";
import {usePageAccess} from "@/app/page-access";
import {
  Badge, Button, DataCard, DataCardGrid, DataTable, EllipsisText, EmptyState,
  FilterBar, InlineStack, MetricStrip, RefreshButton, Resource, RowActions,
  Status, ViewToggle, WorkspaceContent, WorkspaceStage, useListLayout,
  type Column,
} from "@/ui";
import {PluginDetailDrawer, type GatewayPlugin} from "./plugin-detail-drawer";
import {PluginUploadDialog} from "./plugin-upload-dialog";

function stateTone(state: string): "active" | "error" | "disabled" {
  if (state === "enabled") return "active";
  if (state === "error" || state === "incompatible") return "error";
  return "disabled";
}

function stateLabel(state: string): string {
  switch (state) {
    case "enabled": return "已启用";
    case "starting": return "启动中";
    case "error": return "异常";
    case "incompatible": return "不兼容";
    default: return "已停用";
  }
}

export function GatewayPluginsWorkspace({
  siteKey,
  allowPluginUI,
}: {
  siteKey: string;
  allowPluginUI: boolean;
}) {
  const access = usePageAccess("gateway-plugins", siteKey);
  const canWrite = access.can("write");

  const [revision, revise] = useState(0);
  const [layout, setLayout] = useListLayout("gateway-plugins", "table");
  const [selected, setSelected] = useState<GatewayPlugin>();
  const [uploading, setUploading] = useState(false);

  const path = siteKey
    ? `/admin/gateway-plugins?site_key=${encodeURIComponent(siteKey)}`
    : "/admin/gateway-plugins";
  const listState = useResource(
    () => api(path, gatewayPluginListSchema),
    `gateway-plugins:${siteKey}`,
    Boolean(siteKey),
    revision,
  );

  const items = listState?.value?.items ?? [];
  const enabledCount = items.filter(p => p.state === "enabled").length;
  const healthyCount = items.filter(p => p.runtime_healthy).length;

  const columns: Column<GatewayPlugin>[] = [
    {
      id: "name",
      title: "插件",
      width: "primary",
      render: p => (
        <div>
          <EllipsisText text={p.name} className="font-semibold" />
          <div className="muted text-fine">{p.plugin_key} · v{p.version}</div>
        </div>
      ),
    },
    {
      id: "signature",
      title: "签名",
      width: "short",
      hideWhenCompact: true,
      render: p => (
        <Badge variant="soft" tone={p.signature_status === "trusted" ? "ok" : "warn"}>
          {p.signature_status === "trusted" ? "已信任" : "未签名"}
        </Badge>
      ),
    },
    {
      id: "rollout",
      title: "灰度比例",
      width: "number",
      align: "end",
      render: p => <span className="tabular">{p.bindings[0]?.rollout_percent ?? 0}%</span>,
    },
    {
      id: "state",
      title: "状态",
      width: "status",
      align: "center",
      render: p => <Status value={stateTone(p.state)} label={stateLabel(p.state)} />,
    },
    {
      id: "compat",
      title: "兼容性",
      width: "short",
      hideWhenCompact: true,
      render: p => (
        <Badge variant="soft" tone={p.compatibility.compatible ? (p.compatibility.tested ? "ok" : "warn") : "bad"}>
          {p.compatibility.compatible ? (p.compatibility.tested ? "已测试" : "未测试") : "不兼容"}
        </Badge>
      ),
    },
    {
      id: "actions",
      title: "操作",
      width: "action",
      align: "end",
      render: p => (
        <RowActions>
          <Button size="xs" variant="outline" onClick={() => setSelected(p)}>
            <Settings2 aria-hidden />详情
          </Button>
        </RowActions>
      ),
    },
  ];

  return (
    <WorkspaceStage flush>
      <MetricStrip
        flush
        items={[
          {id: "gp-total", label: "已安装插件", value: String(items.length)},
          {id: "gp-enabled", label: "已启用", value: String(enabledCount), tone: enabledCount > 0 ? "accent" : "neutral"},
          {id: "gp-healthy", label: "运行健康", value: String(healthyCount)},
        ]}
      />
      <FilterBar sticky>
        <div className="obs-filter-row">
          {!allowPluginUI && (
            <span className="muted text-fine">插件自定义界面请在该站点的单站面板中打开</span>
          )}
          <div className="obs-filter-spacer">
            <InlineStack density="compact">
              <ViewToggle value={layout} onChange={setLayout} label="插件列表视图" />
              <RefreshButton iconOnly size="default" variant="ghost" label="刷新插件" onClick={() => revise(v => v + 1)} />
              {canWrite && (
                <Button size="default" onClick={() => setUploading(true)}>
                  <Upload aria-hidden />上传插件
                </Button>
              )}
            </InlineStack>
          </div>
        </div>
      </FilterBar>

      <WorkspaceContent>
        <Resource state={listState}>
          {data =>
            data.items.length === 0 ? (
              <EmptyState title="暂无已安装网关插件" description={canWrite ? "可上传 .s2plugin 插件包开始配置。" : "当前站点尚未安装网关插件。"} />
            ) : layout === "table" ? (
              <DataTable
                label="站点网关插件"
                rows={data.items}
                rowID={p => p.id}
                columns={columns}
                onRowClick={setSelected}
                pinActions
              />
            ) : (
              <DataCardGrid ariaLabel="站点网关插件卡片">
                {data.items.map(p => (
                  <DataCard
                    key={p.id}
                    title={p.name}
                    subtitle={`${p.plugin_key} · v${p.version}`}
                    status={<Status value={stateTone(p.state)} label={stateLabel(p.state)} />}
                    metricLabel="灰度比例"
                    metricValue={`${p.bindings[0]?.rollout_percent ?? 0}%`}
                    metricTone={p.state === "enabled" ? "accent" : "neutral"}
                    secondaryLabel="运行健康"
                    secondaryValue={p.runtime_healthy ? "健康" : "未运行"}
                    secondaryTone={p.runtime_healthy ? "ok" : "muted"}
                    stats={[
                      {
                        label: "签名",
                        value: p.signature_status === "trusted" ? "已信任" : "未签名",
                        tone: p.signature_status === "trusted" ? "ok" : "warn",
                      },
                      {
                        label: "兼容性",
                        value: p.compatibility.compatible ? (p.compatibility.tested ? "已测试" : "未测试") : "不兼容",
                        tone: p.compatibility.compatible ? (p.compatibility.tested ? "ok" : "warn") : "bad",
                      },
                      {
                        label: "作者",
                        value: p.author || "未知",
                        tone: "neutral",
                      },
                    ]}
                    tags={
                      <Badge variant="soft" tone={p.manifest.has_ui ? "info" : "neutral"}>
                        {p.manifest.has_ui ? "含自定义界面" : "仅配置项"}
                      </Badge>
                    }
                    actions={
                      <Button size="xs" variant="outline" onClick={() => setSelected(p)}>
                        <Settings2 aria-hidden />详情
                      </Button>
                    }
                  />
                ))}
              </DataCardGrid>
            )
          }
        </Resource>
      </WorkspaceContent>

      {selected && (
        <PluginDetailDrawer
          key={`${siteKey}:${selected.id}`}
          plugin={selected}
          siteKey={siteKey}
          canWrite={canWrite}
          isStandalone={allowPluginUI}
          onClose={() => setSelected(undefined)}
          onChanged={() => revise(v => v + 1)}
        />
      )}

      {uploading && (
        <PluginUploadDialog
          siteKey={siteKey}
          onClose={() => setUploading(false)}
          onUploaded={() => { setUploading(false); revise(v => v + 1); }}
        />
      )}
    </WorkspaceStage>
  );
}
