import {useId, useState} from "react";
import {Settings2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {enumLabel} from "@/lib/format";
import {adminPluginsBundleSchema, builtinPluginStateSchema} from "@/schemas";
import {useAction, useResource} from "@/lib/requests";
import {
  Badge, Button, DataTable, EllipsisText, EmptyState, ErrorLine, Field, Form,
  Input, InsetGroup, InsetRow, Overlay, RefreshButton, Resource, RowActions,
  Select, Stack, Status, Switch, toast, type Column,
} from "@/ui";

type BuiltinModule = z.infer<typeof builtinPluginStateSchema>;

const categoryLabels: Record<string, string> = {
  verifier: "号池验真",
  observability: "运维监控",
  ops: "运维监控",
  page: "扩展页面",
  tools: "运维工具",
  security: "安全风控",
};

export const builtinModulesSection = {
  id: "builtin-modules",
  title: "内置模块",
  hint: "中控台编译期内置扩展模块启停与参数",
  step_up: false,
} as const;

export function BuiltinModulesSection() {
  const [revision, revise] = useState(0);
  const bundle = useResource(() => api("/admin/builtin-modules", adminPluginsBundleSchema), "admin-builtin-modules", true, revision);
  const [editing, setEditing] = useState<BuiltinModule>();
  const act = useAction();

  const columns: Column<BuiltinModule>[] = [
    {id: "name", title: "内置模块", width: "primary", render: mod => <EllipsisText text={mod.name} className="font-semibold" />},
    {id: "cat", title: "分类", width: "short", hideWhenCompact: true, render: mod => <Badge variant="tag">{categoryLabels[mod.category] ?? enumLabel(mod.category)}</Badge>},
    {
      id: "status",
      title: "运行状态",
      width: "status",
      align: "center",
      render: mod => (
        <Status
          value={mod.status === "active" ? "active" : mod.status === "failed" ? "error" : "disabled"}
          label={mod.status === "active" ? "运行中" : mod.status === "failed" ? (mod.reason || "异常") : "已关闭"}
        />
      ),
    },
    {
      id: "enabled",
      title: "启用",
      width: "status",
      align: "center",
      render: mod => (
        <Switch
          hideLabel
          label={`启用 ${mod.name}`}
          checked={mod.enabled}
          disabled={act.busy}
          onChange={next =>
            void act.run(async () => {
              await api(`/admin/builtin-modules/${mod.id}`, z.object({builtin: z.array(builtinPluginStateSchema)}), "PUT", {enabled: next});
              revise(v => v + 1);
            })
          }
        />
      ),
    },
    {
      id: "actions",
      title: "操作",
      width: "action",
      align: "end",
      render: mod => (
        <RowActions>
          {mod.settings.length > 0 ? (
            <Button size="xs" variant="outline" onClick={() => setEditing(mod)}>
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
    <Stack>
      <div className="obs-filter-row">
        <div className="obs-filter-spacer">
          <RefreshButton iconOnly size="default" variant="ghost" label="刷新内置模块" onClick={() => revise(v => v + 1)} />
        </div>
      </div>
      <ErrorLine value={act.error} />
      <Resource state={bundle}>
        {data => (
          <InsetGroup title="编译期内置模块">
            {data.builtin.length === 0 ? (
              <EmptyState title="暂无内置模块" />
            ) : (
              <DataTable label="内置模块" rows={data.builtin} rowID={p => p.id} columns={columns} pinActions />
            )}
          </InsetGroup>
        )}
      </Resource>
      {editing && (
        <BuiltinModuleConfigDrawer
          key={editing.id}
          mod={editing}
          onClose={() => setEditing(undefined)}
          onSaved={() => { setEditing(undefined); revise(v => v + 1); }}
        />
      )}
    </Stack>
  );
}

function BuiltinModuleConfigDrawer({mod, onClose, onSaved}: {mod: BuiltinModule; onClose: () => void; onSaved: () => void}) {
  const formID = useId();
  const [draft, setDraft] = useState<Record<string, unknown>>(() => ({...mod.config}));
  const act = useAction();

  return (
    <Overlay
      open
      drawer
      title={`参数 · ${mod.name}`}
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
            for (const setting of mod.settings) {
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
            await api(`/admin/builtin-modules/${mod.id}`, z.object({builtin: z.array(builtinPluginStateSchema)}), "PUT", {
              config: payload,
            });
            toast(`已保存 ${mod.name} 参数`);
            onSaved();
          })
        }
      >
        {mod.settings.map(setting =>
          setting.kind === "bool" ? (
            <InsetRow key={setting.key} label={setting.title}>
              <Switch
                hideLabel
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
