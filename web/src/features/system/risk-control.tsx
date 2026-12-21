import {useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {adminRiskConfigSchema, adminRiskExcludedAccountSchema, adminRiskLogSchema, empty} from "@/schemas";
import {date} from "@/lib/format";
import {useAction, useDebouncedValue, useResource} from "@/lib/requests";
import {navigateTo} from "@/app/route";
import {usePageAccess} from "@/app/page-access";
import {
  Badge, Button, Checkbox, ChoiceCards, ConfirmDialog, EllipsisText, EmptyState, EntityLink, Feedback, Field, FilterBar, Form, FormGrid, InlineStack, Input, InsetGroup, InsetRow,
  MultiGroupSelect, PasswordInput, RefreshButton, Resource, SaveBar, SearchInput, Select, Status, Switch,
  Segmented, Stack, WorkspaceContent, toast, useSiteKey, withSiteKey, type Column,
} from "@/ui";
import {PromptAudit} from "./prompt-audit";
import {RiskStatusPanel} from "./risk-status";
import {RemoteTable} from "@/ui";

const base = "/admin/risk-control";
const config = adminRiskConfigSchema;
const log = adminRiskLogSchema;

export function RiskControl() {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("risk-control", siteKey).can("write");
  const [view, setView] = useState<"moderation" | "prompt">(() => new URLSearchParams(location.search).get("tab") === "prompt" ? "prompt" : "moderation");
  const switchView = (next: "moderation" | "prompt") => {
    setView(next);
    const params = Object.fromEntries(new URLSearchParams(location.search));
    if (next === "prompt") params.tab = "prompt";
    else delete params.tab;
    navigateTo("risk-control", params, true);
  };
  const [revision, revise] = useState(0);
  const [search, setSearch] = useState("");
  const [target, setTarget] = useState<{id: number; label: string}>();
  const keyword = useDebouncedValue(search.trim());
  const action = useAction();
  const configPath = withSiteKey(base + "/config", siteKey);
  const data = useResource(() => api(configPath, config), configPath, true, revision);
  const columns: Column<z.infer<typeof log>>[] = [
    {id: "actor", title: "用户", width: "primary", render: row => row.user_id ? <EntityLink kind="user" id={row.user_id} label={row.user_email || "用户 #" + row.user_id} /> : "—"},
    {id: "model", title: "分组 / 模型", width: "text", hideWhenCompact: true, render: row => <EllipsisText text={[row.group_name, row.model].filter(Boolean).join(" / ") || "—"} />},
    {id: "action", title: "处理动作", width: "status", align: "center", render: row => <Status value={row.action} />},
    {id: "reason", title: "命中分类", width: "text", hideWhenCompact: true, render: row => row.flagged ? <EllipsisText text={row.highest_category} /> : "—"},
    {id: "time", title: "时间", width: "time", hideWhenNarrow: true, render: row => date(row.created_at)},
    ...(canWrite ? [{
      id: "ops",
      title: "操作",
      width: "action" as const,
      align: "end" as const,
      render: (row: z.infer<typeof log>) => row.user_id && row.user_status === "banned" &&
        <Button size="sm" variant="ghost" onClick={() => { action.clearError(); setTarget({id: row.user_id!, label: row.user_email || "用户 #" + row.user_id}); }}>解除封禁</Button>,
    }] : []),
  ];
  return <WorkspaceContent>
    <Segmented label="风控视图" value={view} options={[["moderation", "内容风控"], ["prompt", "提示词审计"]] as const} onChange={switchView} />
    {view === "prompt" ? <PromptAudit /> : <>
    <RiskStatusPanel />
    <Resource state={data}>{value => <RiskForm key={JSON.stringify(value)} value={value} canWrite={canWrite} onSaved={() => { revise(v => v + 1); toast("风控配置已保存"); }} />}</Resource>
    <InsetGroup title="风控记录">
      <FilterBar>
        <div className="obs-filter-row">
          <SearchInput value={search} onChange={setSearch} placeholder="搜索用户、模型或分类" />
          <div className="obs-filter-spacer">
            <RefreshButton iconOnly size="default" variant="ghost" label="刷新风控记录" onClick={() => revise(v => v + 1)} />
          </div>
        </div>
      </FilterBar>
      <RemoteTable
        path={base + "/logs?" + new URLSearchParams({search: keyword})}
        schema={log}
        columns={columns}
        rowID={row => row.id}
        label="风控记录"
        revision={revision}
        empty={<EmptyState title="暂无风控记录" />}
      />
    </InsetGroup>
    {target && <ConfirmDialog open title="解除封禁" description={"恢复 " + target.label + " 的账号访问。"} confirm="解除封禁"
      busy={action.busy} error={action.error} onClose={() => setTarget(undefined)} onConfirm={() => void action.run(async () => {
        await api(withSiteKey(base + "/users/" + target.id + "/unban", siteKey), empty, "POST");
        setTarget(undefined);
        revise(value => value + 1);
        toast("已解除用户封禁");
      })} />}
    </>}
  </WorkspaceContent>;
}

function RiskForm({value, canWrite, onSaved}: {value: z.infer<typeof config>; canWrite: boolean; onSaved: () => void}) {
  const siteKey = useSiteKey();
  const [enabled, setEnabled] = useState(value.enabled);
  const [allGroups, setAllGroups] = useState(value.all_groups);
  const [groups, setGroups] = useState(value.group_ids);
  const [excludedIDs, setExcludedIDs] = useState<number[]>(value.excluded_account_ids ?? []);
  const [excludedMeta, setExcludedMeta] = useState<Record<number, z.infer<typeof adminRiskExcludedAccountSchema>>>(() => {
    const map: Record<number, z.infer<typeof adminRiskExcludedAccountSchema>> = {};
    for (const acc of value.excluded_accounts ?? []) map[acc.id] = acc;
    return map;
  });
  const [accountQuery, setAccountQuery] = useState("");
  const debouncedAccountQuery = useDebouncedValue(accountQuery.trim(), 240);
  const [autoBan, setAutoBan] = useState(value.auto_ban_enabled);
  const [engine, setEngine] = useState(value.engine || "openai");
  const [mode, setMode] = useState(value.mode || "observe");
  const [record, setRecord] = useState(value.record_non_hits);
  const [dirtyForm, setDirtyForm] = useState(false);
  const [formKey, setFormKey] = useState(0);
  const action = useAction();

  const searchParams = new URLSearchParams({limit: "30", all_groups: String(allGroups)});
  if (debouncedAccountQuery) searchParams.set("search", debouncedAccountQuery);
  if (!allGroups && groups.length > 0) searchParams.set("group_ids", groups.join(","));
  const searchPath = withSiteKey(`${base}/accounts/search?${searchParams.toString()}`, siteKey);
  const searchRes = useResource(
    () => api(searchPath, z.array(adminRiskExcludedAccountSchema)),
    searchPath,
    enabled,
  );

  const missingGroups = enabled && !allGroups && !groups.length;
  const dirty =
    dirtyForm ||
    enabled !== value.enabled ||
    allGroups !== value.all_groups ||
    autoBan !== value.auto_ban_enabled ||
    engine !== (value.engine || "openai") ||
    mode !== (value.mode || "observe") ||
    record !== value.record_non_hits ||
    groups.join(",") !== value.group_ids.join(",") ||
    excludedIDs.join(",") !== (value.excluded_account_ids ?? []).join(",");

  const reset = () => {
    setEnabled(value.enabled);
    setAllGroups(value.all_groups);
    setGroups(value.group_ids);
    setExcludedIDs(value.excluded_account_ids ?? []);
    const map: Record<number, z.infer<typeof adminRiskExcludedAccountSchema>> = {};
    for (const acc of value.excluded_accounts ?? []) map[acc.id] = acc;
    setExcludedMeta(map);
    setAccountQuery("");
    setAutoBan(value.auto_ban_enabled);
    setEngine(value.engine || "openai");
    setMode(value.mode || "observe");
    setRecord(value.record_non_hits);
    setDirtyForm(false);
    setFormKey(k => k + 1);
    action.clearError();
  };

  const toggleExcludedAccount = (acc: z.infer<typeof adminRiskExcludedAccountSchema>, checked: boolean) => {
    setExcludedMeta(prev => ({...prev, [acc.id]: acc}));
    setExcludedIDs(prev => checked ? (prev.includes(acc.id) ? prev : [...prev, acc.id]) : prev.filter(id => id !== acc.id));
  };

  return (
    <Form
      key={formKey}
      busy={action.busy}
      errors={action.fieldErrors}
      onChange={() => setDirtyForm(true)}
      onSubmit={event => {
        const fields = new FormData(event.currentTarget);
        const text = (name: string) => String(fields.get(name) ?? "").trim();
        void action.run(async () => {
          await api(withSiteKey(base + "/config", siteKey), config, "PUT", {
            enabled,
            ...(enabled
              ? {
                  sample_rate: Number(fields.get("sample_rate")),
                  all_groups: allGroups,
                  group_ids: groups,
                  excluded_account_ids: excludedIDs,
                  auto_ban_enabled: autoBan,
                  ban_threshold: autoBan ? Number(fields.get("ban_threshold")) : undefined,
                  engine,
                  mode,
                  record_non_hits: record,
                  hit_retention_days: Number(fields.get("hit_retention_days")),
                  non_hit_retention_days: record ? Number(fields.get("non_hit_retention_days")) : undefined,
                  ...(engine === "openai"
                    ? {
                        base_url: text("base_url"),
                        model: text("model"),
                        api_key: text("api_key") || undefined,
                        timeout_ms: Number(fields.get("timeout_ms")),
                      }
                    : {}),
                  ...(mode === "pre_block"
                    ? {
                        block_status: Number(fields.get("block_status")),
                        block_message: text("block_message"),
                      }
                    : {}),
                }
              : {}),
          });
          onSaved();
        });
      }}
    >
      <InsetGroup title="风控策略配置">
        <InsetRow label="启用内容风控" hint="按抽样比例对请求执行审核与拦截">
          <Switch hideLabel checked={enabled} disabled={!canWrite} onChange={setEnabled} label="启用内容风控" />
        </InsetRow>
        {enabled && (
          <>
            <InsetRow label="处理模式" vertical>
              <ChoiceCards
                label="处理模式"
                value={mode}
                columns={3}
                onChange={setMode}
                options={[
                  {value: "observe", title: "仅观察记录", description: "记录命中分类但正常转发上游请求", disabled: !canWrite},
                  {value: "pre_block", title: "请求前拦截", description: "命中高危分类时直接拒绝并返回状态码", disabled: !canWrite},
                  {value: "off", title: "暂停审核", description: "保留配置但暂停采样检测", disabled: !canWrite},
                ]}
              />
            </InsetRow>
            <InsetRow label="审核引擎与参数" vertical>
              <FormGrid>
                <Field label="审核引擎">
                  <Select value={engine} disabled={!canWrite} onChange={event => setEngine(event.target.value)}>
                    <option value="openai">OpenAI Moderation</option>
                    <option value="typesafe">TypeSafe</option>
                  </Select>
                </Field>
                <Field label="请求抽样比例">
                  <Input name="sample_rate" type="number" suffix="%" min={0} max={100} required disabled={!canWrite} defaultValue={value.sample_rate} />
                </Field>
                {engine === "openai" && (
                  <>
                    <Field label="审核接口地址"><Input name="base_url" type="url" disabled={!canWrite} defaultValue={value.openai.base_url} maxLength={500} /></Field>
                    <Field label="审核模型"><Input name="model" disabled={!canWrite} defaultValue={value.openai.model} maxLength={200} /></Field>
                    <Field label="审核密钥" hint={value.openai.api_key_configured ? "已配置，留空保持原密钥" : undefined}>
                      <PasswordInput name="api_key" toggleLabel="审核密钥" autoComplete="new-password" disabled={!canWrite} maxLength={2000} />
                    </Field>
                    <Field label="请求超时">
                      <Input name="timeout_ms" type="number" suffix="ms" min={1} disabled={!canWrite} defaultValue={value.openai.timeout_ms || 5000} required />
                    </Field>
                  </>
                )}
                {mode === "pre_block" && (
                  <>
                    <Field label="拦截 HTTP 状态码"><Input name="block_status" type="number" min={400} max={599} disabled={!canWrite} defaultValue={value.block_status || 403} required /></Field>
                    <Field label="拦截响应提示"><Input name="block_message" disabled={!canWrite} defaultValue={value.block_message} maxLength={500} /></Field>
                  </>
                )}
                <Field label="命中记录保留期"><Input name="hit_retention_days" type="number" suffix="天" min={0} disabled={!canWrite} defaultValue={value.hit_retention_days} required /></Field>
                {record && <Field label="未命中记录保留期"><Input name="non_hit_retention_days" type="number" suffix="天" min={0} disabled={!canWrite} defaultValue={value.non_hit_retention_days} required /></Field>}
              </FormGrid>
            </InsetRow>
            <InsetRow label="同时保留未命中记录"><Switch hideLabel label="保留未命中记录" disabled={!canWrite} checked={record} onChange={setRecord} /></InsetRow>
            <InsetRow label="覆盖全部调度分组"><Switch hideLabel checked={allGroups} disabled={!canWrite} onChange={setAllGroups} label="覆盖全部分组" /></InsetRow>
            {!allGroups && (
              <InsetRow label="适用调度分组" vertical>
                <MultiGroupSelect value={groups} onChange={canWrite ? setGroups : () => {}} />
              </InsetRow>
            )}
            <InsetRow label="排除的上游账号" hint="命中以下账号的请求将跳过内容风控审核" vertical>
              <Stack>
                {excludedIDs.length > 0 && (
                  <InlineStack wrap density="compact">
                    {excludedIDs.map(accID => {
                      const info = excludedMeta[accID];
                      const label = info ? `${info.name} (${info.platform})` : `账号 #${accID}`;
                      return (
                        <InlineStack key={accID} density="compact">
                          <Badge variant="soft" tone="neutral">{label}</Badge>
                          {canWrite && (
                            <Button
                              type="button"
                              size="xs"
                              variant="ghost"
                              aria-label={`移除排除账号 ${label}`}
                              onClick={() => setExcludedIDs(prev => prev.filter(id => id !== accID))}
                            >
                              移除
                            </Button>
                          )}
                        </InlineStack>
                      );
                    })}
                  </InlineStack>
                )}
                {canWrite && (
                  <>
                    <SearchInput value={accountQuery} onChange={setAccountQuery} placeholder="搜索要排除的上游账号名称" />
                    <Resource state={searchRes}>
                      {items => items.length === 0 ? (
                        <span className="muted text-fine">未找到匹配的账号</span>
                      ) : (
                        <Stack>
                          {items.map(acc => (
                            <Checkbox
                              key={acc.id}
                              label={`${acc.name} (${acc.platform})`}
                              checked={excludedIDs.includes(acc.id)}
                              onChange={next => toggleExcludedAccount(acc, next)}
                            >
                              {acc.name} · {acc.platform} / {acc.type}
                            </Checkbox>
                          ))}
                        </Stack>
                      )}
                    </Resource>
                  </>
                )}
              </Stack>
            </InsetRow>
            <InsetRow label="连续违规自动封禁账号">
              <Switch hideLabel checked={autoBan} disabled={!canWrite} onChange={setAutoBan} label="自动封禁" />
            </InsetRow>
            {autoBan && (
              <InsetRow label="触发封禁命中次数">
                <div className="row-field">
                  <Input name="ban_threshold" type="number" suffix="次" min={1} required disabled={!canWrite} defaultValue={value.ban_threshold} />
                </div>
              </InsetRow>
            )}
          </>
        )}
      </InsetGroup>
      {canWrite && missingGroups && <Feedback>请至少选择一个适用调度分组，或开启「覆盖全部调度分组」后再保存。</Feedback>}
      {canWrite && (
        <SaveBar
          dirty={dirty && !missingGroups}
          busy={action.busy}
          error={action.error}
          submitLabel="保存风控配置"
          onReset={reset}
        />
      )}
    </Form>
  );
}
