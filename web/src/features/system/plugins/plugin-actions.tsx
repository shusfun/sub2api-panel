import {z} from "zod";
import {Puzzle} from "lucide-react";
import {api} from "@/lib/http";
import {adminPluginsBundleSchema} from "@/schemas";
import {useAction, useResource} from "@/lib/requests";
import {Button, ErrorLine, InlineStack, InsetGroup, InsetRow, toast} from "@/ui";

const invokeResultSchema = z.object({
  plugin_id: z.string(),
  tool: z.string(),
  status: z.string(),
});

export type PluginActionTarget = "account" | "group" | "key" | "ops-error";

export function PluginContextActions({
  target,
  entityId,
}: {
  target: PluginActionTarget;
  entityId: number | string;
}) {
  const bundle = useResource(() => api("/admin/plugins", adminPluginsBundleSchema), "admin-plugins", true);
  const run = useAction();

  const actions = (bundle?.value?.market.plugins ?? [])
    .filter(plug => plug.enabled && plug.ready)
    .flatMap(plug =>
      plug.actions
        .filter(act => act.target === target)
        .map(act => ({pluginId: plug.id, pluginName: plug.name, label: act.title, tool: act.id})),
    );

  if (actions.length === 0) return null;

  return (
    <InsetGroup title="插件扩展动作">
      <InsetRow label="已启用插件提供的快捷工具" vertical>
        <InlineStack wrap>
          {actions.map(act => (
            <Button
              key={`${act.pluginId}:${act.tool}`}
              size="xs"
              variant="outline"
              busy={run.busy}
              onClick={() =>
                void run.run(async () => {
                  await api(`/admin/plugins/${encodeURIComponent(act.pluginId)}/invoke`, invokeResultSchema, "POST", {
                    tool: act.tool,
                    params: {target, id: String(entityId)},
                  });
                  toast(`已触发插件动作「${act.label}」`);
                })
              }
            >
              <Puzzle aria-hidden />
              {act.label}
            </Button>
          ))}
        </InlineStack>
        <ErrorLine value={run.error} />
      </InsetRow>
    </InsetGroup>
  );
}
