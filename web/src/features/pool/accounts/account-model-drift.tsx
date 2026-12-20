import {useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {account, accountModelDriftSchema, type AccountModelDrift} from "@/schemas";
import {date} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {
  Badge,
  Button,
  ErrorLine,
  InlineStack,
  InsetGroup,
  InsetRow,
  RefreshButton,
  Resource,
  SegmentBar,
  toast,
  useSiteKey,
  withSiteKey,
} from "@/ui";
import {type AccountRow} from "@/features/pool/shared";

const MAX_INLINE_MODELS = 12;

function ModelTagList({items, tone}: {items: readonly string[]; tone: "bad" | "ok"}) {
  const [expanded, setExpanded] = useState(false);
  const visible = expanded ? items : items.slice(0, MAX_INLINE_MODELS);
  const rest = items.length - visible.length;
  return (
    <InlineStack wrap density="compact">
      {visible.map(model => (
        <Badge key={model} variant="soft" tone={tone}>{model}</Badge>
      ))}
      {rest > 0 && (
        <Button type="button" size="xs" variant="ghost" onClick={() => setExpanded(true)}>
          展开其余 {rest} 个
        </Button>
      )}
    </InlineStack>
  );
}

export function AccountModelDriftBar({
  acc,
  revision,
  onSynced,
}: {
  acc: AccountRow;
  revision: number;
  onSynced: () => void;
}) {
  const siteKey = useSiteKey();
  const [localRev, setLocalRev] = useState(0);
  const op = useAction();
  const driftPath = withSiteKey(`/admin/accounts/${acc.id}/models/drift`, siteKey);
  const driftState = useResource(
    () => api(driftPath, accountModelDriftSchema),
    driftPath,
    true,
    revision + localRev,
  );

  async function syncUpstreamModels() {
    const res = await api(withSiteKey(`/admin/accounts/${acc.id}/models/sync`, siteKey), z.object({models: z.array(z.string())}), "POST", {});
    toast(`已同步 ${res.models.length} 个上游模型`);
    setLocalRev(v => v + 1);
    onSynced();
  }

  async function shrinkMissingModels(drift: AccountModelDrift) {
    const missingSet = new Set(drift.missing_upstream);
    const currentMapping = acc.model_mapping ?? {};
    const nextMapping: Record<string, string> = {};
    for (const [from, to] of Object.entries(currentMapping)) {
      if (!missingSet.has(to) && !missingSet.has(from)) {
        nextMapping[from] = to;
      }
    }
    const currentAllowlist = acc.extra?.model_allowlist ?? [];
    const nextAllowlist = currentAllowlist.filter(model => !missingSet.has(model));
    await api(withSiteKey(`/admin/accounts/${acc.id}`, siteKey), account, "PUT", {
      credentials: {model_mapping: nextMapping},
      ...(currentAllowlist.length > 0 ? {extra: {model_allowlist: nextAllowlist}} : {}),
    });
    toast(`已收缩 ${drift.missing_upstream.length} 个上游已下线模型`);
    setLocalRev(v => v + 1);
    onSynced();
  }

  async function allowNewModels(drift: AccountModelDrift) {
    const currentAllowlist = acc.extra?.model_allowlist ?? [];
    const nextAllowlist = [...new Set([...currentAllowlist, ...drift.new_upstream])];
    await api(withSiteKey(`/admin/accounts/${acc.id}`, siteKey), account, "PUT", {
      extra: {model_allowlist: nextAllowlist},
    });
    toast(`已放行 ${drift.new_upstream.length} 个上游新模型`);
    setLocalRev(v => v + 1);
    onSynced();
  }

  return (
    <InsetGroup
      title="模型漂移对比"
      actions={
        <RefreshButton
          iconOnly
          size="xs"
          variant="ghost"
          label="刷新模型漂移"
          busy={driftState?.loading}
          onClick={() => setLocalRev(v => v + 1)}
        />
      }
    >
      <Resource state={driftState}>
        {drift => {
          const hasMissing = drift.missing_upstream.length > 0;
          const hasNew = drift.new_upstream.length > 0;
          const hasAllowlist = (acc.extra?.model_allowlist?.length ?? 0) > 0;
          return (
            <>
              <InsetRow
                label="上游与本地对照"
                hint={`校验于 ${date(drift.checked_at)} · 上游 ${drift.upstream_count} · 本地 ${drift.mapped_count} · 命中 ${drift.matched_count}`}
              >
                <SegmentBar
                  showLegend
                  segments={[
                    {label: "正常命中", value: drift.matched_count, tone: "ok"},
                    {label: "已下线 404 风险", value: drift.missing_upstream.length, tone: "bad"},
                    {label: "新上线可放行", value: drift.new_upstream.length, tone: "cyan"},
                  ]}
                />
              </InsetRow>
              {hasMissing && (
                <InsetRow label="上游已下线（404 高危）" vertical>
                  <ModelTagList items={drift.missing_upstream} tone="bad" />
                </InsetRow>
              )}
              {hasNew && (
                <InsetRow label="上游新上线可放行" vertical>
                  <ModelTagList items={drift.new_upstream} tone="ok" />
                </InsetRow>
              )}
              {!hasMissing && !hasNew && (
                <InsetRow label="漂移状态"><Badge variant="soft" tone="ok">与上游模型完全一致</Badge></InsetRow>
              )}
              <InsetRow label="快捷同步">
                <InlineStack wrap>
                  <Button type="button" size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(syncUpstreamModels)}>
                    一键同步上游模型
                  </Button>
                  {hasMissing && (
                    <Button type="button" size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(() => shrinkMissingModels(drift))}>
                      一键收缩失效模型
                    </Button>
                  )}
                  {hasNew && hasAllowlist && (
                    <Button type="button" size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(() => allowNewModels(drift))}>
                      一键放行新模型
                    </Button>
                  )}
                </InlineStack>
              </InsetRow>
              <ErrorLine value={op.error} />
            </>
          );
        }}
      </Resource>
    </InsetGroup>
  );
}
