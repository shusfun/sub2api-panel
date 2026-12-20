import {useId, useState} from "react";
import {Settings2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {enumLabel} from "@/lib/format";
import {adminPluginsBundleSchema, builtinPluginStateSchema} from "@/schemas";
import {useAction, useResource} from "@/lib/requests";
import {
  Badge, Button, DataTable, EllipsisText, EmptyState, ErrorLine, Field, FilterBar, Form,
  Input, InsetGroup, InsetRow, MetricStrip, Overlay,
  RefreshButton, Resource, RowActions, Select, Stack, Status, Switch,
  WorkspaceContent, WorkspaceStage, toast, type Column,
} from "@/ui";
import {OfficialPlugins} from "./official-plugins";

type BuiltinPlugin = z.infer<typeof builtinPluginStateSchema>;

const categoryLabels: Record<string, string> = {
  verifier: "号池验真",
  observability: "运维监控",
  ops: "运维监控",
  page: "扩展页面",
  tools: "运维工具",
  security: "安全风控",
};

export function PluginsWorkspace({stepUpEnabled = false}: {stepUpEnabled?: boolean}) {
  const [revision, revise] = useState(0);
  const bundle = useResource(() => api("/admin/plugins", adminPluginsBundleSchema), "admin-plugins", true, revision);
  const [editingBuiltin, setEditingBuiltin] = useState<BuiltinPlugin>();
  const act = useAction();

  const builtinList = bundle?.value?.builtin ?? [];
  const builtinActive = builtinList.filter(p => p.status === "active").length;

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
            {id: "p-builtin", label: "内置模块", value: `${builtinActive} / ${builtinList.length}`, unit: "运行中", tone: builtinActive > 0 ? "accent" : "neutral"},
          ]}
        />
      )}
      <FilterBar sticky>
        <div className="obs-filter-row">
          <div className="obs-filter-spacer">
            <RefreshButton iconOnly size="default" variant="ghost" label="刷新插件" onClick={() => revise(v => v + 1)} />
          </div>
        </div>
        <ErrorLine value={act.error} />
      </FilterBar>

      <WorkspaceContent>
        <Resource state={bundle}>
          {data => (
            <Stack>
              {data.upstream_enabled && <OfficialPlugins stepUpEnabled={stepUpEnabled} />}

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

      {editingBuiltin && (
        <BuiltinPluginConfigDrawer
          key={editingBuiltin.id}
          plugin={editingBuiltin}
          onClose={() => setEditingBuiltin(undefined)}
          onSaved={() => { setEditingBuiltin(undefined); revise(v => v + 1); }}
        />
      )}
    </WorkspaceStage>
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
