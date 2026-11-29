import {useState} from "react";
import {api} from "@/lib/http";
import {account, page, tlsProfileSchema} from "@/schemas";
import {useAction, useResource} from "@/lib/requests";
import {
  Button,
  DatePicker,
  ErrorLine,
  Field,
  Form,
  FormActions,
  FormGrid,
  FormSection,
  Input,
  InsetRow,
  Select,
  Switch,
  Textarea,
  expiryDatePresets,
} from "@/ui";
import {type AccountRow} from "@/features/pool/shared";

type GuardFieldErrors = Partial<Record<
  "windowCostLimit" | "windowCostStickyReserve" | "dailyQuota" | "totalQuota" | "maxSessions" | "rpmLimit" | "expiresDate",
  string
>>;

function parseNonNegNumber(raw: string): number | null {
  if (raw.trim() === "") return null;
  const n = Number(raw);
  return Number.isFinite(n) && n >= 0 ? n : Number.NaN;
}

function parseNonNegInt(raw: string): number | null {
  if (raw.trim() === "") return null;
  const n = Number(raw);
  return Number.isInteger(n) && n >= 0 ? n : Number.NaN;
}

export function AccountGuardForm({
  acc,
  onSaved,
}: {
  acc: AccountRow;
  onSaved: () => void;
}) {
  const save = useAction();
  const extra = acc.extra;
  const [windowCostLimit, setWindowCostLimit] = useState(extra?.window_cost_limit != null ? String(extra.window_cost_limit) : "");
  const [windowCostStickyReserve, setWindowCostStickyReserve] = useState(extra?.window_cost_sticky_reserve != null ? String(extra.window_cost_sticky_reserve) : "");
  const [dailyQuota, setDailyQuota] = useState(extra?.daily_quota != null ? String(extra.daily_quota) : "");
  const [totalQuota, setTotalQuota] = useState(extra?.total_quota != null ? String(extra.total_quota) : "");
  const [maxSessions, setMaxSessions] = useState(extra?.max_sessions != null ? String(extra.max_sessions) : "");
  const [rpmLimit, setRpmLimit] = useState(extra?.rpm_limit != null ? String(extra.rpm_limit) : "");
  const [codexCLIOnly, setCodexCLIOnly] = useState(extra?.codex_cli_only ?? false);
  const [tlsFingerprint, setTlsFingerprint] = useState(extra?.tls_fingerprint ?? false);
  const [tlsProfileID, setTlsProfileID] = useState(extra?.tls_fingerprint_profile_id != null ? String(extra.tls_fingerprint_profile_id) : "");
  const profiles = useResource(() => api("/admin/tls-fingerprint-profiles", page(tlsProfileSchema)), "tls-profiles-select", true);
  const [interceptWarmup, setInterceptWarmup] = useState(extra?.intercept_warmup ?? false);
  const [allowlistText, setAllowlistText] = useState((extra?.model_allowlist ?? []).join("\n"));
  const [expiresDate, setExpiresDate] = useState(acc.expires_at ? new Date(acc.expires_at * 1000).toISOString().slice(0, 10) : "");
  const [autoPauseOnExpired, setAutoPauseOnExpired] = useState(acc.auto_pause_on_expired);
  const [fieldErrors, setFieldErrors] = useState<GuardFieldErrors>({});

  function clearFieldError(key: keyof GuardFieldErrors) {
    setFieldErrors(prev => (prev[key] ? {...prev, [key]: undefined} : prev));
  }

  function validateGuard(): GuardFieldErrors {
    const next: GuardFieldErrors = {};
    const wcl = parseNonNegNumber(windowCostLimit);
    const wcr = parseNonNegNumber(windowCostStickyReserve);
    const dq = parseNonNegNumber(dailyQuota);
    const tq = parseNonNegNumber(totalQuota);
    const ms = parseNonNegInt(maxSessions);
    const rpm = parseNonNegInt(rpmLimit);
    if (Number.isNaN(wcl)) next.windowCostLimit = "请输入大于等于 0 的金额";
    if (Number.isNaN(wcr)) next.windowCostStickyReserve = "请输入大于等于 0 的金额";
    if (wcl != null && !Number.isNaN(wcl) && wcr != null && !Number.isNaN(wcr) && wcl > 0 && wcr > wcl) {
      next.windowCostStickyReserve = "粘性会话预留不能大于窗口成本上限";
    }
    if (Number.isNaN(dq)) next.dailyQuota = "请输入大于等于 0 的金额";
    if (Number.isNaN(tq)) next.totalQuota = "请输入大于等于 0 的金额";
    if (dq != null && !Number.isNaN(dq) && tq != null && !Number.isNaN(tq) && tq > 0 && dq > tq) {
      next.dailyQuota = "每日配额上限不能大于累计配额上限";
    }
    if (Number.isNaN(ms)) next.maxSessions = "请输入大于等于 0 的整数";
    if (Number.isNaN(rpm)) next.rpmLimit = "请输入大于等于 0 的整数";
    if (expiresDate && Number.isNaN(Date.parse(expiresDate + "T23:59:59Z"))) {
      next.expiresDate = "请输入有效的到期日期";
    }
    return next;
  }

  return (
    <Form
      busy={save.busy}
      onSubmit={() => void save.run(async () => {
        const errors = validateGuard();
        setFieldErrors(errors);
        if (Object.values(errors).some(Boolean)) {
          throw new Error("请先修正标红字段后再保存");
        }
        const expEpoch = expiresDate ? Math.floor(new Date(expiresDate + "T23:59:59Z").getTime() / 1000) : undefined;
        const allowlist = allowlistText.split(/\r?\n/).map(s => s.trim()).filter(Boolean);
        await api(`/admin/accounts/${acc.id}`, account, "PUT", {
          ...(expEpoch ? {expires_at: expEpoch} : acc.expires_at ? {clear_expires: true} : {}),
          auto_pause_on_expired: autoPauseOnExpired,
          extra: {
            ...(windowCostLimit.trim() !== "" ? {window_cost_limit: Number(windowCostLimit)} : {}),
            ...(windowCostStickyReserve.trim() !== "" ? {window_cost_sticky_reserve: Number(windowCostStickyReserve)} : {}),
            ...(dailyQuota.trim() !== "" ? {daily_quota: Number(dailyQuota)} : {}),
            ...(totalQuota.trim() !== "" ? {total_quota: Number(totalQuota)} : {}),
            ...(maxSessions.trim() !== "" ? {max_sessions: Number(maxSessions)} : {}),
            ...(rpmLimit.trim() !== "" ? {rpm_limit: Number(rpmLimit)} : {}),
            codex_cli_only: codexCLIOnly,
            tls_fingerprint: tlsFingerprint,
            tls_fingerprint_profile_id: tlsFingerprint && tlsProfileID ? Number(tlsProfileID) : null,
            intercept_warmup: interceptWarmup,
            model_allowlist: allowlist,
          },
        });
        setFieldErrors({});
        onSaved();
      })}
    >
      <FormSection title="成本限额与会话控量">
        <FormGrid>
          <Field label="窗口成本上限 (USD)" error={fieldErrors.windowCostLimit}><Input type="number" min="0" step="0.01" value={windowCostLimit} onChange={e => { setWindowCostLimit(e.target.value); clearFieldError("windowCostLimit"); }} placeholder="不限" /></Field>
          <Field label="粘性会话预留 (USD)" error={fieldErrors.windowCostStickyReserve}><Input type="number" min="0" step="0.01" value={windowCostStickyReserve} onChange={e => { setWindowCostStickyReserve(e.target.value); clearFieldError("windowCostStickyReserve"); }} placeholder="0" /></Field>
          <Field label="每日配额上限 (USD)" error={fieldErrors.dailyQuota}><Input type="number" min="0" step="0.01" value={dailyQuota} onChange={e => { setDailyQuota(e.target.value); clearFieldError("dailyQuota"); }} placeholder="不限" /></Field>
          <Field label="累计配额上限 (USD)" error={fieldErrors.totalQuota}><Input type="number" min="0" step="0.01" value={totalQuota} onChange={e => { setTotalQuota(e.target.value); clearFieldError("totalQuota"); }} placeholder="不限" /></Field>
          <Field label="最大并发会话数 (max_sessions)" error={fieldErrors.maxSessions}><Input type="number" min="0" value={maxSessions} onChange={e => { setMaxSessions(e.target.value); clearFieldError("maxSessions"); }} placeholder="不限" /></Field>
          <Field label="单号 RPM 限制" error={fieldErrors.rpmLimit}><Input type="number" min="0" value={rpmLimit} onChange={e => { setRpmLimit(e.target.value); clearFieldError("rpmLimit"); }} placeholder="不限" /></Field>
        </FormGrid>
      </FormSection>

      <FormSection title="防封特征与模型白名单">
        <InsetRow label="仅允许 Codex CLI 流量"><Switch label="仅 Codex CLI" checked={codexCLIOnly} onChange={setCodexCLIOnly} /></InsetRow>
        <InsetRow label="启用 TLS 指纹伪装"><Switch label="TLS 指纹伪装" checked={tlsFingerprint} onChange={setTlsFingerprint} /></InsetRow>
        {tlsFingerprint && (
          <InsetRow label="TLS 指纹档案" hint="不选择时由上游使用默认档案；档案在「上游规则」页维护">
            <Select value={tlsProfileID} aria-label="TLS 指纹档案" onChange={e => setTlsProfileID(e.target.value)}>
              <option value="">上游默认档案</option>
              {(profiles?.value?.items ?? []).map(p => <option key={p.id} value={String(p.id)}>{p.name}</option>)}
              {tlsProfileID && !(profiles?.value?.items ?? []).some(p => String(p.id) === tlsProfileID) && <option value={tlsProfileID}>档案 #{tlsProfileID}</option>}
            </Select>
          </InsetRow>
        )}
        <InsetRow label="拦截预热探测请求 (intercept_warmup)"><Switch label="拦截预热请求" checked={interceptWarmup} onChange={setInterceptWarmup} /></InsetRow>
        <Field label="单号模型白名单（每行一个，留空不限）">
          <Textarea rows={3} value={allowlistText} onChange={e => setAllowlistText(e.target.value)} placeholder="claude-sonnet-4-5" />
        </Field>
      </FormSection>

      <FormSection title="账号生命周期">
        <FormGrid>
          <Field label="到期日期（留空表示永不过期）" error={fieldErrors.expiresDate}>
            <DatePicker value={expiresDate} placeholder="永不过期" presets={expiryDatePresets} onChange={next => { setExpiresDate(next); clearFieldError("expiresDate"); }} />
          </Field>
        </FormGrid>
        <InsetRow label="到期后自动暂停调度">
          <Switch label="到期自动暂停" checked={autoPauseOnExpired} onChange={setAutoPauseOnExpired} />
        </InsetRow>
      </FormSection>

      <ErrorLine value={save.error} />
      <FormActions>
        <Button type="submit" size="sm" busy={save.busy}>保存防封与生命周期</Button>
      </FormActions>
    </Form>
  );
}
