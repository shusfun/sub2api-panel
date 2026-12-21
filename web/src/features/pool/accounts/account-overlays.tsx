import {useEffect, useId, useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {useAction, useResource} from "@/lib/requests";
import {
  Button,
  ConfirmDialog,
  CopyButton,
  EmptyState,
  ErrorLine,
  Field,
  Form,
  FormGrid,
  FormSection,
  Input,
  InsetGroup,
  InsetRow,
  MultiGroupSelect,
  Overlay,
  ProxySelect,
  RefreshMorphIcon,
  Resource,
  SearchInput,
  Segmented,
  Switch,
  toast,
  useSiteKey,
  withSiteKey,
} from "@/ui";
import {type AccountRow} from "@/features/pool/shared";

export function AccountModelsDialog({accountRow, onClose}: {accountRow?: AccountRow; onClose: () => void}) {
  const siteKey = useSiteKey();
  const [keyword, setKeyword] = useState("");
  const [syncRevision, setSyncRevision] = useState(0);
  const syncOp = useAction();

  useEffect(() => {
    setKeyword("");
  }, [accountRow?.id]);

  const modelsPath = accountRow ? withSiteKey(`/admin/accounts/${accountRow.id}/models`, siteKey) : "acc-models-none";
  const models = useResource(
    () => (accountRow ? api(modelsPath, z.array(z.object({id: z.string(), display_name: z.string()}))) : Promise.resolve([])),
    modelsPath,
    !!accountRow,
    syncRevision,
  );

  const needle = keyword.trim().toLocaleLowerCase();
  const list = (models?.value ?? []).filter(
    m => !needle || m.id.toLocaleLowerCase().includes(needle) || m.display_name.toLocaleLowerCase().includes(needle),
  );

  return (
    <Overlay
      open={!!accountRow}
      title={accountRow ? `可用模型 · ${accountRow.name}` : "可用模型"}
      onClose={onClose}
      busy={syncOp.busy}
      footer={
        <>
          <Button variant="outline" disabled={syncOp.busy} onClick={onClose}>关闭</Button>
          {accountRow && (
            <Button
              busy={syncOp.busy}
              onClick={() =>
                void syncOp.run(async () => {
                  const res = await api(withSiteKey(`/admin/accounts/${accountRow.id}/models/sync`, siteKey), z.object({models: z.array(z.string())}), "POST", {});
                  toast(`已同步 ${res.models.length} 个上游模型`);
                  setSyncRevision(v => v + 1);
                })
              }
            >
              <RefreshMorphIcon />同步上游模型
            </Button>
          )}
        </>
      }
    >
      <SearchInput value={keyword} onChange={setKeyword} placeholder="搜索模型名称或 ID" ariaLabel="搜索可用模型" />
      <ErrorLine value={syncOp.error} />
      <Resource state={models}>
        {all =>
          list.length === 0 ? (
            <EmptyState title={all.length === 0 ? "暂无可用模型" : "没有匹配的模型"} />
          ) : (
            <InsetGroup title={`共 ${list.length} 个模型`}>
              {list.map(item => (
                <InsetRow key={item.id} label={item.display_name || item.id} hint={item.display_name && item.display_name !== item.id ? item.id : undefined}>
                  <CopyButton label={`复制模型 ${item.id}`} getText={async () => item.id} />
                </InsetRow>
              ))}
            </InsetGroup>
          )
        }
      </Resource>
    </Overlay>
  );
}

export function BulkBindAccountsDialog({
  open,
  ids,
  platform,
  revision,
  onClose,
  onSaved,
}: {
  open: boolean;
  ids: readonly number[];
  platform?: string;
  revision: number;
  onClose: () => void;
  onSaved: () => void;
}) {
  const siteKey = useSiteKey();
  const formID = useId();
  const [applyGroups, setApplyGroups] = useState(true);
  const [groupMode, setGroupMode] = useState<"replace" | "append" | "remove">("replace");
  const [groupIDs, setGroupIDs] = useState<number[]>([]);
  const [applyProxy, setApplyProxy] = useState(false);
  const [proxyID, setProxyID] = useState("");
  const [priority, setPriority] = useState("");
  const [concurrency, setConcurrency] = useState("");
  const [rateMultiplier, setRateMultiplier] = useState("");
  const [mixedRiskMsg, setMixedRiskMsg] = useState<string>();
  const op = useAction();

  const hasChanges = applyGroups || applyProxy || priority.trim() !== "" || concurrency.trim() !== "" || rateMultiplier.trim() !== "";

  async function submitBulk(confirmMixedRisk = false) {
    if (!confirmMixedRisk && applyGroups && groupMode !== "remove" && groupIDs.length > 0 && platform) {
      const check = await api(withSiteKey("/admin/accounts/check-mixed-channel", siteKey), z.object({has_risk: z.boolean(), message: z.string().optional()}), "POST", {
        platform,
        group_ids: groupIDs,
      });
      if (check.has_risk) {
        setMixedRiskMsg(check.message || "所选分组存在混渠道风险，确定继续批量绑定吗？");
        return;
      }
    }
    await api(withSiteKey("/admin/accounts/bulk-update", siteKey), z.object({success: z.number(), failed: z.number()}), "POST", {
      account_ids: ids,
      ...(applyGroups ? {group_ids: groupIDs, group_mode: groupMode} : {}),
      ...(applyProxy ? (proxyID ? {proxy_id: Number(proxyID)} : {clear_proxy: true}) : {}),
      ...(priority.trim() !== "" ? {priority: Number(priority)} : {}),
      ...(concurrency.trim() !== "" ? {concurrency: Number(concurrency)} : {}),
      ...(rateMultiplier.trim() !== "" ? {rate_multiplier: Number(rateMultiplier)} : {}),
      ...(confirmMixedRisk ? {confirm_mixed_channel_risk: true} : {}),
    });
    setMixedRiskMsg(undefined);
    onSaved();
  }

  return (
    <>
      <Overlay
        open={open}
        title={`批量调整 ${ids.length} 个账号参数与归属`}
        onClose={onClose}
        busy={op.busy}
        footer={
          <>
            <Button variant="outline" onClick={onClose}>取消</Button>
            <Button type="submit" form={formID} disabled={!hasChanges} busy={op.busy}>执行批量更新</Button>
          </>
        }
      >
        <Form id={formID} busy={op.busy} onSubmit={() => void op.run(() => submitBulk(false))}>
          <FormSection title="分组与代理归属">
            <InsetRow label="同步修改所属调度分组"><Switch hideLabel label="修改所属分组" checked={applyGroups} onChange={setApplyGroups} /></InsetRow>
            {applyGroups && (
              <>
                <Field label="分组更新方式">
                  <Segmented
                    label="分组更新方式"
                    value={groupMode}
                    options={[["replace", "替换"], ["append", "追加"], ["remove", "移除"]] as const}
                    onChange={setGroupMode}
                  />
                </Field>
                <Field label="目标分组列表"><MultiGroupSelect value={groupIDs} revision={revision} onChange={setGroupIDs} /></Field>
              </>
            )}
            <InsetRow label="同步切换代理节点"><Switch hideLabel label="修改代理节点" checked={applyProxy} onChange={setApplyProxy} /></InsetRow>
            {applyProxy && <Field label="目标代理（清空即改回直连）"><ProxySelect value={proxyID} revision={revision} onChange={setProxyID} /></Field>}
          </FormSection>
          <FormSection title="调度参数覆写（留空不改）">
            <FormGrid cols={3}>
              <Field label="优先级"><Input type="number" value={priority} onChange={e => setPriority(e.target.value)} placeholder="留空" /></Field>
              <Field label="最大并发"><Input type="number" min="0" value={concurrency} onChange={e => setConcurrency(e.target.value)} placeholder="留空" /></Field>
              <Field label="成本倍率"><Input type="number" min="0" step="0.01" value={rateMultiplier} onChange={e => setRateMultiplier(e.target.value)} placeholder="留空" /></Field>
            </FormGrid>
          </FormSection>
          <ErrorLine value={op.error} />
        </Form>
      </Overlay>
      <ConfirmDialog
        open={!!mixedRiskMsg}
        title="混渠道批量绑定确认"
        description={mixedRiskMsg ?? ""}
        confirm="确认继续绑定"
        busy={op.busy}
        error={op.error}
        onClose={() => setMixedRiskMsg(undefined)}
        onConfirm={() => void op.run(() => submitBulk(true))}
      />
    </>
  );
}
