import {useEffect, useState, type FormEvent} from "react";
import {ArrowLeft} from "lucide-react";
import type {StandaloneConfig} from "@/schemas";
import {standalonePublicKeyUsageSchema, type StandalonePublicKeyUsage} from "@/schemas/auth";
import {navigatePath} from "@/app/route";
import {count, date} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {useAction} from "@/lib/requests";
import {
  Brand,
  Button,
  DatePicker,
  EmptyState,
  ErrorLine,
  Field,
  Form,
  FormGrid,
  InsetGroup,
  InsetRow,
  PasswordInput,
  StageCard,
  Status,
  rangeEndPresets,
  rangeStartPresets,
} from "@/ui";
import {safeLogoUrl} from "../auth/auth-shell";
import {formatUserStatusLabel} from "../user/logic";

export function StandaloneKeyUsagePage({
  config,
}: {
  config: StandaloneConfig;
}) {
  const siteName = config.site_name || "Sub2API";
  const logo = safeLogoUrl(config.site_logo);
  const [apiKey, setApiKey] = useState("");
  const [showKey, setShowKey] = useState(false);
  const [startDate, setStartDate] = useState("");
  const [endDate, setEndDate] = useState("");
  const [unavailable, setUnavailable] = useState(false);
  const [result, setResult] = useState<StandalonePublicKeyUsage>();
  const action = useAction();

  useEffect(() => {
    document.title = `密钥用量查询 · ${siteName}`;
  }, [siteName]);

  function submitQuery(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setResult(undefined);
    setUnavailable(false);
    void action.run(async () => {
      const trimmedKey = apiKey.trim();
      if (!trimmedKey) {
        throw new Error("请输入 API 密钥。");
      }
      if (Boolean(startDate) !== Boolean(endDate) || (startDate && endDate && startDate > endDate)) {
        throw new Error("请选择完整的起止日期范围。");
      }
      const query = new URLSearchParams();
      if (startDate && endDate) {
        query.set("start_date", startDate);
        query.set("end_date", endDate);
      }
      const suffix = query.toString() ? `?${query.toString()}` : "";
      let response: Response;
      try {
        response = await fetch(`/api/public/key-usage${suffix}`, {
          method: "GET",
          credentials: "omit",
          cache: "no-store",
          redirect: "error",
          headers: {
            Authorization: `Bearer ${trimmedKey}`,
          },
          signal: AbortSignal.timeout(15000),
        });
      } catch {
        setUnavailable(true);
        return;
      }
      if (response.status === 404 || response.status === 501 || response.status === 502 || response.status === 503) {
        setUnavailable(true);
        return;
      }
      if (response.status === 401 || response.status === 403) {
        throw new Error("密钥无效或已被停用。");
      }
      if (response.status === 429) {
        throw new Error("查询过于频繁，请稍后再试。");
      }
      if (!response.ok) {
        throw new Error("查询失败，请稍后重试。");
      }
      const json: unknown = await response.json().catch(() => null);
      const parsed = standalonePublicKeyUsageSchema.safeParse(json);
      if (!parsed.success) {
        setUnavailable(true);
        return;
      }
      setResult(parsed.data);
    });
  }

  const backHref = config.backend_mode_enabled ? "/login" : "/home";

  return (
    <StageCard
      size={result ? "lg" : "md"}
      title="密钥用量查询"
      subtitle="使用 API 密钥查询剩余额度与消耗汇总"
      brand={<Brand name={siteName} logo={logo} />}
      topActions={
        <Button variant="ghost" size="sm" onClick={() => navigatePath(backHref)}>
          <ArrowLeft aria-hidden />
          {config.backend_mode_enabled ? "返回登录" : "返回首页"}
        </Button>
      }
    >
      <Form className="login-form" busy={action.busy} onSubmit={submitQuery}>
        <Field label="API 密钥">
          <PasswordInput
            name="api_key"
            visible={showKey}
            onVisibleChange={setShowKey}
            autoComplete="off"
            value={apiKey}
            onChange={event => setApiKey(event.target.value)}
            required
          />
        </Field>
        <FormGrid cols={2}>
          <Field label="开始日期（选填）">
            <DatePicker name="start_date" value={startDate} onChange={setStartDate} presets={rangeStartPresets} />
          </Field>
          <Field label="结束日期（选填）">
            <DatePicker name="end_date" value={endDate} onChange={setEndDate} presets={rangeEndPresets} />
          </Field>
        </FormGrid>
        <ErrorLine value={action.error} />
        <Button type="submit" size="lg" busy={action.busy}>
          查询用量
        </Button>
      </Form>

      {unavailable && (
        <EmptyState
          title="查询服务暂不可用"
          description="站点用量服务暂时无法响应，请稍后重试。"
        />
      )}

      {result && (
        <InsetGroup inset title="查询结果">
          <InsetRow label="模式">
            <Status
              value={result.mode === "quota_limited" ? "enabled" : "active"}
              label={result.mode === "quota_limited" ? "限额" : "不限额"}
            />
          </InsetRow>
          <InsetRow label="有效性">
            <Status value={result.is_valid ? "valid" : "disabled"} label={result.is_valid ? "有效" : "无效"} />
          </InsetRow>
          {result.status && (
            <InsetRow label="状态">
              <Status value={result.status} label={formatUserStatusLabel(result.status)} />
            </InsetRow>
          )}
          {result.plan_name && <InsetRow label="套餐">{result.plan_name}</InsetRow>}
          {result.balance_micros !== undefined && (
            <InsetRow label="余额">{moneyMicros(result.balance_micros)}</InsetRow>
          )}
          {result.limit_micros !== undefined && (
            <InsetRow label="总额度">{moneyMicros(result.limit_micros)}</InsetRow>
          )}
          {result.used_micros !== undefined && (
            <InsetRow label="已用额度">{moneyMicros(result.used_micros)}</InsetRow>
          )}
          {result.remaining_micros !== undefined && (
            <InsetRow label="剩余额度">{moneyMicros(result.remaining_micros)}</InsetRow>
          )}
          {result.expires_at && (
            <InsetRow label="有效期">{date(result.expires_at)}</InsetRow>
          )}
          {result.today && (
            <InsetRow label="今日消耗">
              {count.format(result.today.requests)} 次 · {count.format(result.today.total_tokens)} Tokens · {moneyMicros(result.today.actual_cost_micros)}
            </InsetRow>
          )}
          {result.total && (
            <InsetRow label="累计消耗">
              {count.format(result.total.requests)} 次 · {count.format(result.total.total_tokens)} Tokens · {moneyMicros(result.total.actual_cost_micros)}
            </InsetRow>
          )}
          {result.rate_limits && result.rate_limits.length > 0 && result.rate_limits.map(rl => (
            <InsetRow key={rl.window} label={`窗口限额 (${rl.window})`}>
              已用 {moneyMicros(rl.used_micros)} / {moneyMicros(rl.limit_micros)} · 剩余 {moneyMicros(rl.remaining_micros)}
            </InsetRow>
          ))}
        </InsetGroup>
      )}
    </StageCard>
  );
}
