import {useState} from "react";
import {api} from "@/lib/http";
import {fromMicros, parseUsdToMicros} from "@/lib/money";
import {account, page, tlsProfileSchema} from "@/schemas";
import {useAction, useResource} from "@/lib/requests";
import {
  DatePicker,
  Field,
  Form,
  FormGrid,
  FormSection,
  Input,
  InsetRow,
  SaveBar,
  Select,
  Switch,
  Textarea,
  expiryDatePresets,
  useSiteKey,
  withSiteKey,
} from "@/ui";
import {type AccountRow} from "@/features/pool/shared";

type GuardFieldErrors = Partial<Record<
  "windowCostLimit" | "windowCostStickyReserve" | "dailyQuota" | "totalQuota" | "maxSessions" | "rpmLimit" | "expiresDate",
  string
>>;

function parseNonNegMicros(raw: string): number | null {
  if (raw.trim() === "") return null;
  const n = parseUsdToMicros(raw, false);
  return n === null ? Number.NaN : n;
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
  const siteKey = useSiteKey();
  const save = useAction();
  const extra = acc.extra;
  const initialWindowCostLimit = extra?.window_cost_limit_micros != null ? String(fromMicros(extra.window_cost_limit_micros) ?? "") : "";
  const initialWindowCostStickyReserve = extra?.window_cost_sticky_reserve_micros != null ? String(fromMicros(extra.window_cost_sticky_reserve_micros) ?? "") : "";
  const initialDailyQuota = extra?.daily_quota_micros != null ? String(fromMicros(extra.daily_quota_micros) ?? "") : "";
  const initialTotalQuota = extra?.total_quota_micros != null ? String(fromMicros(extra.total_quota_micros) ?? "") : "";
  const initialMaxSessions = extra?.max_sessions != null ? String(extra.max_sessions) : "";
  const initialRpmLimit = extra?.rpm_limit != null ? String(extra.rpm_limit) : "";
  const initialCodexCLIOnly = extra?.codex_cli_only ?? false;
  const initialTlsFingerprint = extra?.tls_fingerprint ?? false;
  const initialTlsProfileID = extra?.tls_fingerprint_profile_id != null ? String(extra.tls_fingerprint_profile_id) : "";
  const initialInterceptWarmup = extra?.intercept_warmup ?? false;
  const initialAllowlistText = (extra?.model_allowlist ?? []).join("\n");
  const initialExpiresDate = acc.expires_at ? new Date(acc.expires_at * 1000).toISOString().slice(0, 10) : "";

  const [windowCostLimit, setWindowCostLimit] = useState(initialWindowCostLimit);
  const [windowCostStickyReserve, setWindowCostStickyReserve] = useState(initialWindowCostStickyReserve);
  const [dailyQuota, setDailyQuota] = useState(initialDailyQuota);
  const [totalQuota, setTotalQuota] = useState(initialTotalQuota);
  const [maxSessions, setMaxSessions] = useState(initialMaxSessions);
  const [rpmLimit, setRpmLimit] = useState(initialRpmLimit);
  const [codexCLIOnly, setCodexCLIOnly] = useState(initialCodexCLIOnly);
  const [tlsFingerprint, setTlsFingerprint] = useState(initialTlsFingerprint);
  const [tlsProfileID, setTlsProfileID] = useState(initialTlsProfileID);
  const tlsProfilesPath = withSiteKey("/admin/tls-fingerprint-profiles", siteKey);
  const profiles = useResource(() => api(tlsProfilesPath, page(tlsProfileSchema)), tlsProfilesPath, true);
  const [interceptWarmup, setInterceptWarmup] = useState(initialInterceptWarmup);
  const [allowlistText, setAllowlistText] = useState(initialAllowlistText);
  const [expiresDate, setExpiresDate] = useState(initialExpiresDate);
  const [autoPauseOnExpired, setAutoPauseOnExpired] = useState(acc.auto_pause_on_expired);
  const [fieldErrors, setFieldErrors] = useState<GuardFieldErrors>({});

  const isDirty =
    windowCostLimit !== initialWindowCostLimit ||
    windowCostStickyReserve !== initialWindowCostStickyReserve ||
    dailyQuota !== initialDailyQuota ||
    totalQuota !== initialTotalQuota ||
    maxSessions !== initialMaxSessions ||
    rpmLimit !== initialRpmLimit ||
    codexCLIOnly !== initialCodexCLIOnly ||
    tlsFingerprint !== initialTlsFingerprint ||
    tlsProfileID !== initialTlsProfileID ||
    interceptWarmup !== initialInterceptWarmup ||
    allowlistText !== initialAllowlistText ||
    expiresDate !== initialExpiresDate ||
    autoPauseOnExpired !== acc.auto_pause_on_expired;

  function resetForm() {
    setWindowCostLimit(initialWindowCostLimit);
    setWindowCostStickyReserve(initialWindowCostStickyReserve);
    setDailyQuota(initialDailyQuota);
    setTotalQuota(initialTotalQuota);
    setMaxSessions(initialMaxSessions);
    setRpmLimit(initialRpmLimit);
    setCodexCLIOnly(initialCodexCLIOnly);
    setTlsFingerprint(initialTlsFingerprint);
    setTlsProfileID(initialTlsProfileID);
    setInterceptWarmup(initialInterceptWarmup);
    setAllowlistText(initialAllowlistText);
    setExpiresDate(initialExpiresDate);
    setAutoPauseOnExpired(acc.auto_pause_on_expired);
    setFieldErrors({});
    save.clearError();
  }

  function clearFieldError(key: keyof GuardFieldErrors) {
    setFieldErrors(prev => (prev[key] ? {...prev, [key]: undefined} : prev));
  }

  function validateGuard(): GuardFieldErrors {
    const next: GuardFieldErrors = {};
    const wcl = parseNonNegMicros(windowCostLimit);
    const wcr = parseNonNegMicros(windowCostStickyReserve);
    const dq = parseNonNegMicros(dailyQuota);
    const tq = parseNonNegMicros(totalQuota);
    const ms = parseNonNegInt(maxSessions);
    const rpm = parseNonNegInt(rpmLimit);
    if (Number.isNaN(wcl)) next.windowCostLimit = "请输入大于等于 0 的金额（最多 6 位小数）";
    if (Number.isNaN(wcr)) next.windowCostStickyReserve = "请输入大于等于 0 的金额（最多 6 位小数）";
    if (wcl != null && !Number.isNaN(wcl) && wcr != null && !Number.isNaN(wcr) && wcl > 0 && wcr > wcl) {
      next.windowCostStickyReserve = "粘性会话预留不能大于窗口成本上限";
    }
    if (Number.isNaN(dq)) next.dailyQuota = "请输入大于等于 0 的金额（最多 6 位小数）";
    if (Number.isNaN(tq)) next.totalQuota = "请输入大于等于 0 的金额（最多 6 位小数）";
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
        await api(withSiteKey(`/admin/accounts/${acc.id}`, siteKey), account, "PUT", {
          ...(expEpoch ? {expires_at: expEpoch} : acc.expires_at ? {clear_expires: true} : {}),
          auto_pause_on_expired: autoPauseOnExpired,
          extra: {
            // 显式传 null 才会触发后端 clearableExtraKeys 清除旧限额；缺省会被后端视为保持原值。
            window_cost_limit_micros: windowCostLimit.trim() !== "" ? parseUsdToMicros(windowCostLimit, false) : null,
            window_cost_sticky_reserve_micros: windowCostStickyReserve.trim() !== "" ? parseUsdToMicros(windowCostStickyReserve, false) : null,
            daily_quota_micros: dailyQuota.trim() !== "" ? parseUsdToMicros(dailyQuota, false) : null,
            total_quota_micros: totalQuota.trim() !== "" ? parseUsdToMicros(totalQuota, false) : null,
            max_sessions: maxSessions.trim() !== "" ? Number(maxSessions) : null,
            rpm_limit: rpmLimit.trim() !== "" ? Number(rpmLimit) : null,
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
          <Field label="窗口成本上限 ($)" error={fieldErrors.windowCostLimit}><Input type="number" min="0" step="0.000001" value={windowCostLimit} onChange={e => { setWindowCostLimit(e.target.value); clearFieldError("windowCostLimit"); }} placeholder="不限" /></Field>
          <Field label="粘性会话预留 ($)" error={fieldErrors.windowCostStickyReserve}><Input type="number" min="0" step="0.000001" value={windowCostStickyReserve} onChange={e => { setWindowCostStickyReserve(e.target.value); clearFieldError("windowCostStickyReserve"); }} placeholder="0" /></Field>
          <Field label="每日配额上限 ($)" error={fieldErrors.dailyQuota}><Input type="number" min="0" step="0.000001" value={dailyQuota} onChange={e => { setDailyQuota(e.target.value); clearFieldError("dailyQuota"); }} placeholder="不限" /></Field>
          <Field label="累计配额上限 ($)" error={fieldErrors.totalQuota}><Input type="number" min="0" step="0.000001" value={totalQuota} onChange={e => { setTotalQuota(e.target.value); clearFieldError("totalQuota"); }} placeholder="不限" /></Field>
          <Field label="最大并发会话数" error={fieldErrors.maxSessions}><Input type="number" min="0" value={maxSessions} onChange={e => { setMaxSessions(e.target.value); clearFieldError("maxSessions"); }} placeholder="不限" /></Field>
          <Field label="单号 RPM 限制" error={fieldErrors.rpmLimit}><Input type="number" min="0" value={rpmLimit} onChange={e => { setRpmLimit(e.target.value); clearFieldError("rpmLimit"); }} placeholder="不限" /></Field>
        </FormGrid>
      </FormSection>

      <FormSection title="防封特征与模型白名单">
        <InsetRow label="仅允许 Codex CLI 流量"><Switch label="仅 Codex CLI" checked={codexCLIOnly} onChange={setCodexCLIOnly} /></InsetRow>
        <InsetRow label="启用 TLS 指纹伪装"><Switch label="TLS 指纹伪装" checked={tlsFingerprint} onChange={setTlsFingerprint} /></InsetRow>
        {tlsFingerprint && (
          <InsetRow label="TLS 指纹档案">
            <Select value={tlsProfileID} aria-label="TLS 指纹档案" onChange={e => setTlsProfileID(e.target.value)}>
              <option value="">上游默认档案</option>
              {(profiles?.value?.items ?? []).map(p => <option key={p.id} value={String(p.id)}>{p.name}</option>)}
              {tlsProfileID && !(profiles?.value?.items ?? []).some(p => String(p.id) === tlsProfileID) && <option value={tlsProfileID}>已存档案</option>}
            </Select>
          </InsetRow>
        )}
        <InsetRow label="拦截预热探测请求"><Switch label="拦截预热请求" checked={interceptWarmup} onChange={setInterceptWarmup} /></InsetRow>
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

      <SaveBar
        dirty={isDirty}
        busy={save.busy}
        error={save.error}
        submitLabel="保存防封与生命周期"
        onReset={resetForm}
      />
    </Form>
  );
}
