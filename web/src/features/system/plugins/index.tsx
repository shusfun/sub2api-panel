import {useEffect, useId, useState} from "react";
import {ExternalLink, FolderOpen, Settings2, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {enumLabel} from "@/lib/format";
import {adminPluginsBundleSchema, builtinPluginStateSchema, extMarketOverviewSchema} from "@/schemas";
import {useAction, useResource} from "@/lib/requests";
import {
  Badge, Button, ConfirmDialog, DataTable, EllipsisText, EmptyState, ErrorLine, Field, FilterBar, Form,
  InlineStack, Input, InsetGroup, InsetRow, MetricStrip, Overlay, PluginSandboxFrame,
  RefreshButton, RefreshMorphIcon, Resource, RowActions, Select, Stack, Status, Switch, Tooltip,
  WorkspaceContent, WorkspaceStage, toast, type Column,
} from "@/ui";
import {OfficialPlugins} from "./official-plugins";

type ExtPlugin = z.infer<typeof extMarketOverviewSchema>["plugins"][number];
type BuiltinPlugin = z.infer<typeof builtinPluginStateSchema>;

const scopeLabels: Record<string, string> = {
  "probe:ephemeral-key": "签发短效验真密钥",
  "models:catalog": "读取模型目录",
  "public:config": "读取站点公开配置",
  "site:config": "读取站点公开配置",
  "public:patrol": "读取巡检状态",
  "patrol:read": "读取巡检状态",
};

const categoryLabels: Record<string, string> = {
  verifier: "号池验真",
  ops: "运维监控",
  page: "扩展页面",
  tools: "运维工具",
  security: "安全风控",
};

const permissionLabel = (scope: string) => scopeLabels[scope] ?? enumLabel(scope);

export function PluginsWorkspace({stepUpEnabled = false}: {stepUpEnabled?: boolean}) {
  const [revision, revise] = useState(0);
  const bundle = useResource(() => api("/admin/plugins", adminPluginsBundleSchema), "admin-plugins", true, revision);
  const [marketURL, setMarketURL] = useState("");
  const [folderOpen, setFolderOpen] = useState(false);
  const [folderPath, setFolderPath] = useState("");
  const [editingExt, setEditingExt] = useState<ExtPlugin>();
  const [editingBuiltin, setEditingBuiltin] = useState<BuiltinPlugin>();
  const [removingExt, setRemovingExt] = useState<ExtPlugin>();
  const [previewPlugin, setPreviewPlugin] = useState<ExtPlugin>();
  const act = useAction();

  useEffect(() => {
    if (bundle?.value?.market.market_url !== undefined) {
      setMarketURL(bundle.value.market.market_url);
    }
  }, [bundle?.value?.market.market_url]);

  const extList = bundle?.value?.market.plugins ?? [];
  const builtinList = bundle?.value?.builtin ?? [];
  const extEnabled = extList.filter(p => p.enabled).length;
  const builtinActive = builtinList.filter(p => p.status === "active").length;

  const extColumns: Column<ExtPlugin>[] = [
    {
      id: "name",
      title: "插件名称",
      render: plug => (
        <div>
          <InlineStack density="compact" wrap>
            <EllipsisText text={plug.name} className="font-semibold" />
            {plug.version && <span className="muted text-fine weir-digits">v{plug.version}</span>}
            {plug.license && <Badge variant="tag">{plug.license}</Badge>}
          </InlineStack>
          <div className="muted text-fine">{plug.publisher}{plug.repo ? ` · ${plug.repo}` : ""}</div>
        </div>
      ),
    },
    {
      id: "perms",
      title: "权限范围",
      hideWhenCompact: true,
      render: plug =>
        plug.permissions.length > 0 ? (
          <InlineStack density="compact" wrap>
            {plug.permissions.slice(0, 3).map(perm => (
              <Badge key={perm} variant="soft" tone="info">{permissionLabel(perm)}</Badge>
            ))}
            {plug.permissions.length > 3 && (
              <Tooltip content={plug.permissions.slice(3).map(permissionLabel).join("、")} side="top">
                <Badge variant="tag">+{plug.permissions.length - 3}</Badge>
              </Tooltip>
            )}
          </InlineStack>
        ) : (
          <span className="muted">无需权限</span>
        ),
    },
    {
      id: "status",
      title: "状态",
      align: "center",
      render: plug => (
        <Status
          value={plug.ready ? "active" : plug.enabled ? "pending" : "disabled"}
          label={plug.ready ? "已就绪" : plug.enabled ? (plug.status_note || "待配置") : "未启用"}
        />
      ),
    },
    {
      id: "enabled",
      title: "启用",
      align: "center",
      render: plug => (
        <Switch
          label={`启用 ${plug.name}`}
          checked={plug.enabled}
          disabled={act.busy}
          onChange={next =>
            void act.run(async () => {
              await api(`/admin/plugins/external/${encodeURIComponent(plug.id)}`, extMarketOverviewSchema, "PUT", {enabled: next});
              toast(`${next ? "已启用" : "已停用"} ${plug.name}`);
              revise(v => v + 1);
            })
          }
        />
      ),
    },
    {
      id: "actions",
      title: "操作",
      align: "end",
      render: plug => (
        <RowActions>
          {plug.option_specs.length > 0 && (
            <Button size="xs" variant="outline" onClick={() => setEditingExt(plug)}>
              <Settings2 aria-hidden />配置
            </Button>
          )}
          {plug.page && plug.enabled && plug.ready && (
            <Button size="xs" variant="outline" onClick={() => setPreviewPlugin(plug)}>视图</Button>
          )}
          {plug.homepage && (
            <Button size="icon-xs" variant="ghost" title="访问主页" aria-label={`访问 ${plug.name} 主页`} onClick={() => window.open(plug.homepage, "_blank", "noopener,noreferrer")}>
              <ExternalLink aria-hidden />
            </Button>
          )}
          {!plug.official_seed && plug.installed && (
            <Button
              size="icon-xs"
              variant="ghost"
              title="移除插件"
              aria-label={`移除 ${plug.name}`}
              busy={act.busy}
              onClick={() => { act.clearError(); setRemovingExt(plug); }}
            >
              <Trash2 aria-hidden />
            </Button>
          )}
        </RowActions>
      ),
    },
  ];

  const builtinColumns: Column<BuiltinPlugin>[] = [
    {id: "name", title: "内置模块", render: plugin => <EllipsisText text={plugin.name} className="font-semibold" />},
    {id: "cat", title: "分类", hideWhenCompact: true, render: plugin => <Badge variant="tag">{categoryLabels[plugin.category] ?? enumLabel(plugin.category)}</Badge>},
    {
      id: "status",
      title: "运行状态",
      align: "center",
      render: plugin => (
        <Status
          value={plugin.status === "active" ? "active" : plugin.status === "failed" ? "error" : "disabled"}
          label={plugin.status === "active" ? "运行中" : plugin.status === "failed" ? (plugin.reason || "异常") : "已关闭"}
        />
      ),
    },
    {
      id: "enabled",
      title: "启用",
      align: "center",
      render: plugin => (
        <Switch
          label={`启用 ${plugin.name}`}
          checked={plugin.enabled}
          disabled={act.busy}
          onChange={next =>
            void act.run(async () => {
              await api(`/admin/plugins/builtin/${plugin.id}`, z.object({builtin: z.array(builtinPluginStateSchema)}), "PUT", {enabled: next});
              revise(v => v + 1);
            })
          }
        />
      ),
    },
    {
      id: "actions",
      title: "操作",
      align: "end",
      render: plugin => (
        <RowActions>
          {plugin.settings.length > 0 ? (
            <Button size="xs" variant="outline" onClick={() => setEditingBuiltin(plugin)}>
              <Settings2 aria-hidden />参数
            </Button>
          ) : (
            <span className="muted text-fine">—</span>
          )}
        </RowActions>
      ),
    },
  ];

  return (
    <WorkspaceStage flush>
      {bundle?.value && (
        <MetricStrip
          flush
          items={[
            {id: "p-ext", label: "外部扩展", value: `${extEnabled} / ${extList.length}`, unit: "已启用", tone: extEnabled > 0 ? "ok" : "neutral"},
            {id: "p-builtin", label: "内置模块", value: `${builtinActive} / ${builtinList.length}`, unit: "运行中", tone: builtinActive > 0 ? "accent" : "neutral"},
          ]}
        />
      )}
      <FilterBar sticky>
        <div className="obs-filter-row">
          <Input
            aria-label="插件市场地址"
            value={marketURL}
            onChange={e => setMarketURL(e.target.value)}
            placeholder="市场清单地址（留空用默认源）"
            endAddon={
              <Button
                size="xs"
                variant="outline"
                busy={act.busy}
                onClick={() =>
                  void act.run(async () => {
                    await api("/admin/plugins/market/refresh", extMarketOverviewSchema, "POST", {
                      market_url: marketURL.trim() || "default",
                    });
                    toast("已同步外部插件市场清单");
                    revise(v => v + 1);
                  })
                }
              >
                <RefreshMorphIcon />同步
              </Button>
            }
          />
          <div className="obs-filter-spacer">
            <RefreshButton iconOnly size="default" variant="ghost" label="刷新插件" onClick={() => revise(v => v + 1)} />
            <Button variant="outline" onClick={() => { act.clearError(); setFolderOpen(true); }}><FolderOpen aria-hidden />挂载本地目录</Button>
          </div>
        </div>
        <ErrorLine value={act.error} />
      </FilterBar>

      <WorkspaceContent>
        <Resource state={bundle}>
          {data => (
            <Stack>
              {data.upstream_enabled && <OfficialPlugins stepUpEnabled={stepUpEnabled} />}

              <InsetGroup title="外部扩展插件">
                {data.market.plugins.length === 0 ? (
                  <EmptyState title="暂无外部插件" />
                ) : (
                  <DataTable label="外部扩展插件" rows={data.market.plugins} rowID={p => p.id} columns={extColumns} pinActions />
                )}
              </InsetGroup>

              <InsetGroup title="编译期内置模块">
                {data.builtin.length === 0 ? (
                  <EmptyState title="暂无内置模块" />
                ) : (
                  <DataTable label="内置模块" rows={data.builtin} rowID={p => p.id} columns={builtinColumns} pinActions />
                )}
              </InsetGroup>
            </Stack>
          )}
        </Resource>
      </WorkspaceContent>

      {editingExt && (
        <ExtPluginConfigDrawer
          key={editingExt.id}
          plugin={editingExt}
          onClose={() => setEditingExt(undefined)}
          onSaved={() => { setEditingExt(undefined); revise(v => v + 1); }}
        />
      )}

      {editingBuiltin && (
        <BuiltinPluginConfigDrawer
          key={editingBuiltin.id}
          plugin={editingBuiltin}
          onClose={() => setEditingBuiltin(undefined)}
          onSaved={() => { setEditingBuiltin(undefined); revise(v => v + 1); }}
        />
      )}

      <Overlay
        open={folderOpen}
        onClose={() => { act.clearError(); setFolderOpen(false); }}
        title="挂载受控本地插件目录"
        footer={
          <InlineStack>
            <Button variant="outline" onClick={() => { act.clearError(); setFolderOpen(false); }}>取消</Button>
            <Button type="submit" form="mount-plugin-folder" busy={act.busy}>校验并挂载</Button>
          </InlineStack>
        }
      >
        <Form
          id="mount-plugin-folder"
          busy={act.busy}
          onSubmit={e => {
            e.preventDefault();
            void act.run(async () => {
              await api("/admin/plugins/external/folder", extMarketOverviewSchema, "POST", {folder: folderPath.trim()});
              setFolderPath("");
              setFolderOpen(false);
              toast("已挂载本地插件包");
              revise(v => v + 1);
            });
          }}
        >
          <Field label="服务器本地插件目录路径">
            <Input value={folderPath} onChange={e => setFolderPath(e.target.value)} placeholder="./data/ext-plugins/my-plugin" required />
          </Field>
          <ErrorLine value={act.error} />
        </Form>
      </Overlay>

      <Overlay
        open={Boolean(previewPlugin)}
        onClose={() => setPreviewPlugin(undefined)}
        title={previewPlugin?.page?.title ?? previewPlugin?.name ?? "插件沙箱视图"}
        footer={<Button variant="outline" onClick={() => setPreviewPlugin(undefined)}>关闭</Button>}
      >
        {previewPlugin && (
          <PluginSandboxFrame pluginId={previewPlugin.id} title={previewPlugin.name} permissions={previewPlugin.permissions} />
        )}
      </Overlay>

      <ConfirmDialog
        open={Boolean(removingExt)}
        title="移除外部插件"
        description={removingExt ? `确定移除插件「${removingExt.name}」吗？` : ""}
        confirm="移除插件"
        busy={act.busy}
        error={act.error}
        onClose={() => { act.clearError(); setRemovingExt(undefined); }}
        onConfirm={() => removingExt && void act.run(async () => {
          await api(`/admin/plugins/external/${encodeURIComponent(removingExt.id)}`, extMarketOverviewSchema, "DELETE");
          toast(`已移除 ${removingExt.name}`);
          setRemovingExt(undefined);
          revise(v => v + 1);
        })}
      />
    </WorkspaceStage>
  );
}

function ExtPluginConfigDrawer({plugin, onClose, onSaved}: {plugin: ExtPlugin; onClose: () => void; onSaved: () => void}) {
  const formID = useId();
  const [draft, setDraft] = useState<Record<string, string>>(() => ({...plugin.options}));
  const act = useAction();

  return (
    <Overlay
      open
      drawer
      title={`配置 ${plugin.name}`}
      busy={act.busy}
      onClose={onClose}
      footer={
        <>
          <Button variant="outline" onClick={onClose}>取消</Button>
          <Button type="submit" form={formID} busy={act.busy}>保存配置</Button>
        </>
      }
    >
      <Form
        id={formID}
        busy={act.busy}
        onSubmit={() =>
          void act.run(async () => {
            await api(`/admin/plugins/external/${encodeURIComponent(plugin.id)}`, extMarketOverviewSchema, "PUT", {
              enabled: plugin.enabled,
              options: draft,
            });
            toast(`已更新 ${plugin.name} 配置`);
            onSaved();
          })
        }
      >
        {plugin.option_specs.map(spec => (
          <Field key={spec.key} label={spec.title}>
            <Input
              value={draft[spec.key] ?? ""}
              placeholder={spec.default || "留空使用默认"}
              onChange={e => setDraft(prev => ({...prev, [spec.key]: e.target.value}))}
            />
          </Field>
        ))}
        <ErrorLine value={act.error} />
      </Form>
    </Overlay>
  );
}

function BuiltinPluginConfigDrawer({plugin, onClose, onSaved}: {plugin: BuiltinPlugin; onClose: () => void; onSaved: () => void}) {
  const formID = useId();
  const [draft, setDraft] = useState<Record<string, unknown>>(() => ({...plugin.config}));
  const act = useAction();

  return (
    <Overlay
      open
      drawer
      title={`参数 · ${plugin.name}`}
      busy={act.busy}
      onClose={onClose}
      footer={
        <>
          <Button variant="outline" onClick={onClose}>取消</Button>
          <Button type="submit" form={formID} busy={act.busy}>保存参数</Button>
        </>
      }
    >
      <Form
        id={formID}
        busy={act.busy}
        onSubmit={() =>
          void act.run(async () => {
            const payload: Record<string, unknown> = {...draft};
            for (const setting of plugin.settings) {
              if (setting.kind === "int") {
                const raw = payload[setting.key];
                if (raw === "" || raw === undefined || raw === null) {
                  throw new Error(`请输入「${setting.title}」的整数值`);
                }
                const parsed = Number(raw);
                if (!Number.isInteger(parsed)) {
                  throw new Error(`「${setting.title}」须为有效整数`);
                }
                payload[setting.key] = parsed;
              }
            }
            await api(`/admin/plugins/builtin/${plugin.id}`, z.object({builtin: z.array(builtinPluginStateSchema)}), "PUT", {
              config: payload,
            });
            toast(`已保存 ${plugin.name} 参数`);
            onSaved();
          })
        }
      >
        {plugin.settings.map(setting =>
          setting.kind === "bool" ? (
            <InsetRow key={setting.key} label={setting.title}>
              <Switch
                label={setting.title}
                checked={Boolean(draft[setting.key])}
                onChange={next => setDraft(prev => ({...prev, [setting.key]: next}))}
              />
            </InsetRow>
          ) : setting.enum && setting.enum.length > 0 ? (
            <Field key={setting.key} label={setting.title}>
              <Select
                aria-label={setting.title}
                value={String(draft[setting.key] ?? "")}
                onChange={e => setDraft(prev => ({...prev, [setting.key]: e.target.value}))}
              >
                {setting.enum.map(opt => (
                  <option key={opt} value={opt}>{opt}</option>
                ))}
              </Select>
            </Field>
          ) : (
            <Field key={setting.key} label={setting.title}>
              <Input
                aria-label={setting.title}
                type={setting.kind === "int" ? "number" : "text"}
                min={setting.min}
                max={setting.max}
                value={String(draft[setting.key] ?? "")}
                onChange={e => setDraft(prev => ({...prev, [setting.key]: setting.kind === "int" ? (e.target.value === "" ? "" : Number(e.target.value)) : e.target.value}))}
              />
            </Field>
          ),
        )}
        <ErrorLine value={act.error} />
      </Form>
    </Overlay>
  );
}
