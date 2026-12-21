import {useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {account, upstreamGroupPreviewSchema} from "@/schemas";
import {useAction} from "@/lib/requests";
import {
  Button,
  CollapsibleSection,
  ConfirmDialog,
  ErrorLine,
  Field,
  Form,
  FormGrid,
  FormSection,
  InlineStack,
  Input,
  InsetGroup,
  InsetRow,
  MultiGroupSelect,
  PasswordInput,
  ProxySelect,
  SaveBar,
  Switch,
  Textarea,
  toast,
  useSiteKey,
  withSiteKey,
} from "@/ui";
import {type AccountRow} from "@/features/pool/shared";
import {resolveAccountJumpURL} from "./account-helpers";
import {AccountModelDriftBar} from "./account-model-drift";

type ConfigFieldErrors = Partial<Record<
  "name" | "consoleURL" | "concurrency" | "priority" | "multiplier" | "baseURL" | "mapping" | "customHeaders",
  string
>>;

function validateConsoleURL(raw: string): string | undefined {
  const value = raw.trim();
  if (!value) return undefined;
  if (value.length > 512) return "跳转路径不能超过 512 个字符";
  if (/[\r\n\t]/.test(value)) return "跳转路径不能包含换行或制表符";
  if (value.startsWith("/")) {
    if (value.startsWith("//") || value.includes("\\")) return "相对路径请以单个 / 开头，且不能包含反斜杠";
    return undefined;
  }
  try {
    const parsed = new URL(value);
    if ((parsed.protocol !== "http:" && parsed.protocol !== "https:") || !parsed.host) {
      return "请填写以 / 开头的相对路径或完整 http(s) 网址";
    }
    return undefined;
  } catch {
    return "请填写以 / 开头的相对路径或完整 http(s) 网址";
  }
}

function validateHttpURL(raw: string): string | undefined {
  const value = raw.trim();
  if (!value) return undefined;
  try {
    const parsed = new URL(value);
    if ((parsed.protocol !== "http:" && parsed.protocol !== "https:") || !parsed.host) {
      return "请输入有效的 http:// 或 https:// 地址";
    }
    return undefined;
  } catch {
    return "请输入有效的 http:// 或 https:// 地址";
  }
}

export function AccountConfigForm({
  acc,
  revision,
  onSaved,
  onRequestDelete,
}: {
  acc: AccountRow;
  revision: number;
  onSaved: () => void;
  onRequestDelete: () => void;
}) {
  const save = useAction();
  const [name, setName] = useState(acc.name);
  const [consoleURL, setConsoleURL] = useState(acc.console_url ?? "");
  const [notes, setNotes] = useState(acc.notes);
  const initialProxyID = acc.proxy_id ? String(acc.proxy_id) : "";
  const initialConsoleURL = acc.console_url ?? "";
  const initialBaseURL = acc.base_url ?? "";
  const initialOrg = acc.organization ?? "";
  const initialProject = acc.project ?? "";
  const initialRegion = acc.region ?? "";
  const initialAccessKeyID = acc.access_key_id ?? "";
  const initialGcpProjectID = acc.project_id ?? "";
  const initialGcpLocation = acc.location ?? "";
  const siteKey = useSiteKey();
  const [proxyID, setProxyID] = useState(initialProxyID);
  const [groupIDs, setGroupIDs] = useState<number[]>(acc.group_ids);
  const [concurrency, setConcurrency] = useState(String(acc.concurrency));
  const [priority, setPriority] = useState(String(acc.priority));
  const [multiplier, setMultiplier] = useState(String(acc.rate_multiplier));
  const [enabled, setEnabled] = useState(acc.status === "active");
  const initialGroupSync = acc.extra?.upstream_billing_group_sync_enabled ?? false;
  const [groupSyncEnabled, setGroupSyncEnabled] = useState(initialGroupSync);
  const previewOp = useAction();
  const [newApiKey, setNewApiKey] = useState("");
  const [baseURL, setBaseURL] = useState(initialBaseURL);
  const [org, setOrg] = useState(initialOrg);
  const [project, setProject] = useState(initialProject);
  const [region, setRegion] = useState(initialRegion);
  const [accessKeyID, setAccessKeyID] = useState(initialAccessKeyID);
  const [secretAccessKey, setSecretAccessKey] = useState("");
  const [sessionToken, setSessionToken] = useState("");
  const [gcpProjectID, setGcpProjectID] = useState(initialGcpProjectID);
  const [gcpLocation, setGcpLocation] = useState(initialGcpLocation);
  const [saJSON, setSaJSON] = useState("");
  const [customHeadersText, setCustomHeadersText] = useState(
    Object.keys(acc.custom_headers ?? {}).map(k => `${k} = `).join("\n"),
  );
  const initialHeadersText = Object.keys(acc.custom_headers ?? {}).map(k => `${k} = `).join("\n");
  const [mapping, setMapping] = useState(Object.entries(acc.model_mapping ?? {}).map(([from, to]) => from + " = " + to).join("\n"));
  const mappingText = Object.entries(acc.model_mapping ?? {}).map(([from, to]) => from + " = " + to).join("\n");
  const [mixedRiskMsg, setMixedRiskMsg] = useState<string>();
  const [fieldErrors, setFieldErrors] = useState<ConfigFieldErrors>({});

  const isDirty =
    name !== acc.name ||
    consoleURL !== initialConsoleURL ||
    notes !== acc.notes ||
    proxyID !== initialProxyID ||
    JSON.stringify(groupIDs) !== JSON.stringify(acc.group_ids) ||
    concurrency !== String(acc.concurrency) ||
    priority !== String(acc.priority) ||
    multiplier !== String(acc.rate_multiplier) ||
    enabled !== (acc.status === "active") ||
    groupSyncEnabled !== initialGroupSync ||
    newApiKey !== "" ||
    baseURL !== initialBaseURL ||
    org !== initialOrg ||
    project !== initialProject ||
    region !== initialRegion ||
    accessKeyID !== initialAccessKeyID ||
    secretAccessKey !== "" ||
    sessionToken !== "" ||
    gcpProjectID !== initialGcpProjectID ||
    gcpLocation !== initialGcpLocation ||
    saJSON !== "" ||
    customHeadersText !== initialHeadersText ||
    mapping !== mappingText;

  function resetForm() {
    setName(acc.name);
    setConsoleURL(initialConsoleURL);
    setNotes(acc.notes);
    setProxyID(initialProxyID);
    setGroupIDs(acc.group_ids);
    setConcurrency(String(acc.concurrency));
    setPriority(String(acc.priority));
    setMultiplier(String(acc.rate_multiplier));
    setEnabled(acc.status === "active");
    setGroupSyncEnabled(initialGroupSync);
    setNewApiKey("");
    setBaseURL(initialBaseURL);
    setOrg(initialOrg);
    setProject(initialProject);
    setRegion(initialRegion);
    setAccessKeyID(initialAccessKeyID);
    setSecretAccessKey("");
    setSessionToken("");
    setGcpProjectID(initialGcpProjectID);
    setGcpLocation(initialGcpLocation);
    setSaJSON("");
    setCustomHeadersText(initialHeadersText);
    setMapping(mappingText);
    setFieldErrors({});
    save.clearError();
  }

  function clearFieldError(key: keyof ConfigFieldErrors) {
    setFieldErrors(prev => (prev[key] ? {...prev, [key]: undefined} : prev));
  }

  function validateForm(): ConfigFieldErrors {
    const next: ConfigFieldErrors = {};
    const trimmedName = name.trim();
    if (!trimmedName) next.name = "请填写账号名称";
    else if (trimmedName.length > 100) next.name = "账号名称不能超过 100 个字符";

    const consoleErr = validateConsoleURL(consoleURL);
    if (consoleErr) next.consoleURL = consoleErr;

    const concNum = Number(concurrency === "" ? 0 : concurrency);
    if (!Number.isInteger(concNum) || concNum < 0 || concNum > 10000) {
      next.concurrency = "请输入 0–10000 之间的整数";
    }

    const prioNum = Number(priority === "" ? 0 : priority);
    if (!Number.isInteger(prioNum) || prioNum < -1000 || prioNum > 10000) {
      next.priority = "请输入 -1000–10000 之间的整数";
    }

    const multNum = Number(multiplier === "" ? 1 : multiplier);
    if (!Number.isFinite(multNum) || multNum < 0) {
      next.multiplier = "倍率不能小于 0";
    }

    if (acc.type === "apikey" || acc.type === "upstream") {
      const urlErr = validateHttpURL(baseURL);
      if (urlErr) next.baseURL = urlErr;
    }

    if (mapping !== mappingText) {
      const entries = mapping.split(/\r?\n/).map(line => line.trim()).filter(Boolean).map(line => line.split("=").map(value => value.trim()));
      if (entries.some(pair => pair.length !== 2 || !pair[0] || !pair[1]) || new Set(entries.map(pair => pair[0])).size !== entries.length) {
        next.mapping = "每行填写一个不重复的模型映射，格式为「请求模型 = 上游模型」";
      }
    }

    if (customHeadersText !== initialHeadersText) {
      const lines = customHeadersText.split(/\r?\n/).map(l => l.trim()).filter(Boolean);
      if (lines.some(line => line.indexOf("=") <= 0)) {
        next.customHeaders = "每行格式需为「HeaderName = Value」（留空值则保留原密文）";
      }
    }
    return next;
  }

  async function submitAccount(confirmMixedRisk = false) {
    const errors = validateForm();
    setFieldErrors(errors);
    if (Object.values(errors).some(Boolean)) {
      throw new Error("请先修正标红字段后再保存");
    }
    const credentials: Record<string, unknown> = {};
    if (newApiKey.trim()) credentials.api_key = newApiKey.trim();
    if (baseURL.trim() !== (acc.base_url ?? "")) credentials.base_url = baseURL.trim();
    if (org.trim() !== (acc.organization ?? "")) credentials.organization = org.trim();
    if (project.trim() !== (acc.project ?? "")) credentials.project = project.trim();
    if (region.trim() !== (acc.region ?? "")) credentials.region = region.trim();
    if (accessKeyID.trim() !== (acc.access_key_id ?? "")) credentials.access_key_id = accessKeyID.trim();
    if (secretAccessKey.trim()) credentials.secret_access_key = secretAccessKey.trim();
    if (sessionToken.trim()) credentials.session_token = sessionToken.trim();
    if (gcpProjectID.trim() !== (acc.project_id ?? "")) credentials.project_id = gcpProjectID.trim();
    if (gcpLocation.trim() !== (acc.location ?? "")) credentials.location = gcpLocation.trim();
    if (saJSON.trim()) credentials.service_account_json = saJSON.trim();
    if (customHeadersText !== initialHeadersText) {
      const headers: Record<string, string> = {};
      for (const line of customHeadersText.split(/\r?\n/).map(l => l.trim()).filter(Boolean)) {
        const idx = line.indexOf("=");
        if (idx > 0) headers[line.slice(0, idx).trim()] = line.slice(idx + 1).trim();
      }
      credentials.custom_headers = headers;
    }
    if (mapping !== mappingText) {
      const entries = mapping.split(/\r?\n/).map(line => line.trim()).filter(Boolean).map(line => line.split("=").map(value => value.trim()));
      credentials.model_mapping = Object.fromEntries(entries);
    }
    if (!confirmMixedRisk && groupIDs.length > 0 && groupIDs.join(",") !== acc.group_ids.join(",")) {
      const check = await api(withSiteKey("/admin/accounts/check-mixed-channel", siteKey), z.object({has_risk: z.boolean(), message: z.string().optional()}), "POST", {
        platform: acc.platform,
        group_ids: groupIDs,
        account_id: acc.id,
      });
      if (check.has_risk) {
        setMixedRiskMsg(check.message || "所选分组存在混渠道风险，确定继续绑定吗？");
        return;
      }
    }
    await api(withSiteKey(`/admin/accounts/${acc.id}`, siteKey), account, "PUT", {
      name: name.trim(),
      notes,
      status: enabled ? "active" : "inactive",
      ...(proxyID ? {proxy_id: Number(proxyID)} : {clear_proxy: true}),
      group_ids: groupIDs,
      concurrency: concurrency.trim() === "" ? 0 : Number(concurrency),
      priority: priority.trim() === "" ? 0 : Number(priority),
      rate_multiplier: multiplier.trim() === "" ? 1 : Number(multiplier),
      ...(groupSyncEnabled !== initialGroupSync || acc.extra?.upstream_billing_group_sync_enabled !== undefined ? {upstream_billing_group_sync_enabled: groupSyncEnabled} : {}),
      ...(consoleURL.trim() !== (acc.console_url ?? "") ? {console_url: consoleURL.trim()} : {}),
      ...(Object.keys(credentials).length ? {credentials} : {}),
      ...(confirmMixedRisk ? {confirm_mixed_channel_risk: true} : {}),
    });
    setNewApiKey("");
    setSecretAccessKey("");
    setSessionToken("");
    setSaJSON("");
    setMixedRiskMsg(undefined);
    setFieldErrors({});
    onSaved();
  }

  const previewJump = resolveAccountJumpURL({name, base_url: baseURL, console_url: consoleURL});
  const hasAdvancedRouting = mapping.trim().length > 0 || customHeadersText.trim().length > 0 || Boolean(fieldErrors.mapping || fieldErrors.customHeaders);

  return (
    <>
      <AccountModelDriftBar acc={acc} revision={revision} onSynced={onSaved} />
      <Form busy={save.busy} onSubmit={() => void save.run(() => submitAccount(false))}>
        <FormSection title="基本参数与归属">
          <InsetRow label="账号启用状态">
            <Switch hideLabel label="账号启用" checked={enabled} onChange={setEnabled} />
          </InsetRow>
          <FormGrid>
            <Field label="账号名称" error={fieldErrors.name}>
              <Input
                required
                value={name}
                onChange={e => { setName(e.target.value); clearFieldError("name"); }}
              />
            </Field>
            <Field
              label="控制台跳转路径"
              hint={!fieldErrors.consoleURL && previewJump ? `点击标题打开：${previewJump}` : undefined}
              error={fieldErrors.consoleURL}
            >
              <Input
                value={consoleURL}
                onChange={e => { setConsoleURL(e.target.value); clearFieldError("consoleURL"); }}
                onBlur={() => {
                  const err = validateConsoleURL(consoleURL);
                  setFieldErrors(prev => ({...prev, consoleURL: err}));
                }}
                placeholder="https://... 或 /console"
              />
            </Field>
          </FormGrid>
          <FormGrid>
            <Field label="挂载代理出口">
              <ProxySelect value={proxyID} revision={revision} onChange={setProxyID} />
            </Field>
            <Field label="运维备注">
              <Input value={notes} onChange={e => setNotes(e.target.value)} />
            </Field>
          </FormGrid>
          <Field label="所属调度分组">
            <MultiGroupSelect value={groupIDs} platform={acc.platform} revision={revision} onChange={setGroupIDs} />
          </Field>
        </FormSection>

        <FormSection title="调度权重与上游凭据">
          <FormGrid cols={3}>
            <Field label="最大并发连接" error={fieldErrors.concurrency}>
              <Input
                type="number"
                min="0"
                max="10000"
                value={concurrency}
                onChange={e => { setConcurrency(e.target.value); clearFieldError("concurrency"); }}
              />
            </Field>
            <Field label="调度优先级" error={fieldErrors.priority}>
              <Input
                type="number"
                min="-1000"
                max="10000"
                value={priority}
                onChange={e => { setPriority(e.target.value); clearFieldError("priority"); }}
              />
            </Field>
            <Field label="账号成本倍率" error={fieldErrors.multiplier}>
              <Input
                type="number"
                min="0"
                step="0.01"
                value={multiplier}
                onChange={e => { setMultiplier(e.target.value); clearFieldError("multiplier"); }}
              />
            </Field>
          </FormGrid>
          {(acc.type === "apikey" || acc.type === "upstream") && (
            <>
              <FormGrid>
                <Field label="上游地址" error={fieldErrors.baseURL}>
                  <Input
                    type="url"
                    value={baseURL}
                    onChange={event => { setBaseURL(event.target.value); clearFieldError("baseURL"); }}
                    onBlur={() => {
                      const err = validateHttpURL(baseURL);
                      setFieldErrors(prev => ({...prev, baseURL: err}));
                    }}
                    placeholder="https://api.example.com"
                  />
                </Field>
                <Field label="更新上游 API Key（留空不改）">
                  <PasswordInput toggleLabel="API Key" autoComplete="new-password" value={newApiKey} onChange={e => setNewApiKey(e.target.value)} placeholder="留空保留当前密钥" />
                </Field>
              </FormGrid>
              <InsetRow label="同步上游分组信息" hint="随上游计费探测自动同步上游分组名称与备注">
                <InlineStack density="compact">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    busy={previewOp.busy}
                    onClick={() => void previewOp.run(async () => {
                      const preview = await api(
                        withSiteKey("/admin/accounts/upstream-billing-probe/group-preview", siteKey),
                        upstreamGroupPreviewSchema,
                        "POST",
                        {account_id: acc.id},
                      );
                      const updates: string[] = [];
                      if (preview.group_name?.trim()) {
                        setName(preview.group_name.trim());
                        updates.push("名称");
                      }
                      if (preview.group_description?.trim()) {
                        setNotes(preview.group_description.trim());
                        updates.push("备注");
                      }
                      toast(updates.length > 0 ? `已从上游分组预览填入${updates.join("与")}` : "上游未返回可填入的分组信息");
                    })}
                  >
                    分组预览
                  </Button>
                  <Switch hideLabel label="同步上游分组信息" checked={groupSyncEnabled} onChange={setGroupSyncEnabled} />
                </InlineStack>
              </InsetRow>
              <ErrorLine value={previewOp.error} />
            </>
          )}
          {acc.platform === "openai" && (
            <FormGrid>
              <Field label="OpenAI 组织"><Input value={org} onChange={e => setOrg(e.target.value)} placeholder="org-..." /></Field>
              <Field label="OpenAI 项目"><Input value={project} onChange={e => setProject(e.target.value)} placeholder="proj_..." /></Field>
            </FormGrid>
          )}
          {acc.type === "bedrock" && (
            <FormGrid>
              <Field label="AWS 区域"><Input value={region} onChange={e => setRegion(e.target.value)} placeholder="us-east-1" /></Field>
              <Field label="Access Key ID"><Input value={accessKeyID} onChange={e => setAccessKeyID(e.target.value)} placeholder="AKIA..." /></Field>
              <Field label="Secret Access Key（留空不改）"><PasswordInput toggleLabel="Secret Access Key" autoComplete="new-password" value={secretAccessKey} onChange={e => setSecretAccessKey(e.target.value)} placeholder="留空保留当前密钥" /></Field>
              <Field label="临时会话令牌（可选）"><PasswordInput toggleLabel="Session Token" autoComplete="new-password" value={sessionToken} onChange={e => setSessionToken(e.target.value)} /></Field>
            </FormGrid>
          )}
          {acc.type === "service_account" && (
            <FormGrid>
              <Field label="GCP 项目 ID"><Input value={gcpProjectID} onChange={e => setGcpProjectID(e.target.value)} /></Field>
              <Field label="GCP 区域"><Input value={gcpLocation} onChange={e => setGcpLocation(e.target.value)} placeholder="us-central1" /></Field>
              <Field label="服务账号 JSON（留空不改）"><Textarea rows={3} value={saJSON} onChange={e => setSaJSON(e.target.value)} /></Field>
            </FormGrid>
          )}
          <CollapsibleSection
            title="模型映射与自定义请求头"
            summary={fieldErrors.mapping || fieldErrors.customHeaders ? "有格式错误" : hasAdvancedRouting ? "已配置" : "选填"}
            defaultOpen={hasAdvancedRouting}
          >
            <div className="acct-detail-fold-body">
              <Field label="模型映射" hint="每行一条：请求模型 = 上游模型" error={fieldErrors.mapping}>
                <Textarea rows={4} value={mapping} onChange={event => { setMapping(event.target.value); clearFieldError("mapping"); }} />
              </Field>
              <Field label="自定义请求头" hint="每行一条：HeaderName = Value（留空保留原密文）" error={fieldErrors.customHeaders}>
                <Textarea rows={3} value={customHeadersText} onChange={event => { setCustomHeadersText(event.target.value); clearFieldError("customHeaders"); }} />
              </Field>
            </div>
          </CollapsibleSection>
        </FormSection>

        <InsetGroup title="危险操作">
          <InsetRow label="删除该上游账号" hint="删除后无法恢复，请确认该账号已无在线依赖">
            <Button type="button" variant="destructive" size="sm" onClick={onRequestDelete}>删除账号</Button>
          </InsetRow>
        </InsetGroup>

        <SaveBar
          dirty={isDirty}
          busy={save.busy}
          error={save.error}
          submitLabel="保存账号配置"
          onReset={resetForm}
        />
      </Form>
      <ConfirmDialog
        open={!!mixedRiskMsg}
        title="混渠道绑定风险确认"
        description={mixedRiskMsg ?? ""}
        confirm="确认继续绑定"
        busy={save.busy}
        error={save.error}
        onClose={() => setMixedRiskMsg(undefined)}
        onConfirm={() => void save.run(() => submitAccount(true))}
      />
    </>
  );
}
