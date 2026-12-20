import {useState, type MutableRefObject} from "react";
import {
  Badge,
  Button,
  FormGrid,
  FormSection,
  Input,
  InsetGroup,
  InsetRow,
  MaskedSecret,
  PasswordInput,
  Select,
  StepUpDialog,
  type DirtyTracker,
} from "@/ui";
import {date} from "@/lib/format";
import type {FleetAccountDetail} from "@/schemas/fleet-supply";
import {DirtyField} from "./command-status";

const DEFAULT_PLATFORMS = ["openai", "anthropic", "gemini", "grok"];
const DEFAULT_TLS_OPTIONS = ["默认", "Chrome 131", "Safari 18", "Firefox 133"];

function oauthStatusLabel(status: string | null): string {
  switch (status) {
    case "valid": return "授权有效";
    case "expiring": return "即将过期";
    case "expired": return "已过期";
    case "unlinked": return "未授权";
    default: return status || "未知";
  }
}

export function AccountAccessTab({
  detail,
  tracker,
  draftRef,
  canWrite,
  onReplaceKey,
  onReauthorize,
  busy,
}: {
  detail: FleetAccountDetail;
  tracker: DirtyTracker;
  draftRef: MutableRefObject<Record<string, string | boolean>>;
  canWrite: boolean;
  onReplaceKey: (apiKey: string, totp: string) => Promise<void>;
  onReauthorize: () => void;
  busy: boolean;
}) {
  const acc = detail.access;
  const [replaceOpen, setReplaceOpen] = useState(false);
  const [newKey, setNewKey] = useState("");
  const [replaceError, setReplaceError] = useState("");
  const [replaceBusy, setReplaceBusy] = useState(false);

  const proxyOptions = acc.proxy_options.length ? acc.proxy_options : [acc.proxy_name || "直连"];
  const tlsOptions = acc.tls_options.length ? acc.tls_options : DEFAULT_TLS_OPTIONS;

  const setField = (key: string, nextVal: string, origVal: string) => {
    draftRef.current[key] = nextVal;
    tracker.set(key, nextVal, origVal);
  };

  const handleConfirmReplaceKey = async ({totp}: {totp: string}) => {
    const trimmed = newKey.trim();
    if (!trimmed) {
      setReplaceError("请输入新的 API Key。");
      return;
    }
    setReplaceBusy(true);
    setReplaceError("");
    try {
      await onReplaceKey(trimmed, totp);
      setNewKey("");
      setReplaceOpen(false);
    } catch (err) {
      setReplaceError(err instanceof Error ? err.message : "替换失败，请重试。");
    } finally {
      setReplaceBusy(false);
    }
  };

  return (
    <div className="stack">
      <FormSection
        title="上游接入"
        description={`修改后由 ${detail.site_name} 的 Gate 调官方接口写入。`}
      >
        <FormGrid cols={2}>
          <DirtyField tracker={tracker} fieldKey="name" label="显示名称">
            <Input
              name="name"
              defaultValue={detail.name}
              disabled={!canWrite || busy}
              onChange={e => setField("name", e.currentTarget.value, detail.name)}
            />
          </DirtyField>

          <DirtyField tracker={tracker} fieldKey="platform" label="平台">
            <Select
              name="platform"
              defaultValue={detail.platform}
              disabled={!canWrite || busy}
              onChange={e => setField("platform", e.target.value, detail.platform)}
            >
              {[...new Set([detail.platform, ...DEFAULT_PLATFORMS].filter(Boolean))].map(plat => (
                <option key={plat} value={plat}>{plat}</option>
              ))}
            </Select>
          </DirtyField>
        </FormGrid>

        {detail.official ? (
          <InsetGroup title="授权方式">
            <InsetRow
              label="OAuth 官号"
              hint={acc.oauth_expires_at ? `刷新令牌到期：${date(acc.oauth_expires_at)}` : "刷新令牌到期时间未知"}
            >
              <Badge variant="soft" tone={acc.oauth_status === "valid" ? "ok" : acc.oauth_status === "expired" ? "bad" : "warn"}>
                {oauthStatusLabel(acc.oauth_status)}
              </Badge>
              {canWrite && (
                <Button size="sm" variant="outline" disabled={busy} onClick={onReauthorize}>
                  重新授权
                </Button>
              )}
            </InsetRow>
          </InsetGroup>
        ) : (
          <div className="stack">
            <DirtyField
              tracker={tracker}
              fieldKey="base_url"
              label="上游地址"
              hint="只允许公网 HTTPS 地址；修改此项保存时需二次验证。"
            >
              <Input
                name="base_url"
                className="code-mono"
                defaultValue={acc.base_url ?? ""}
                placeholder="https://example.com"
                disabled={!canWrite || busy}
                onChange={e => setField("base_url", e.currentTarget.value, acc.base_url ?? "")}
              />
            </DirtyField>

            <InsetGroup title="API Key">
              <InsetRow
                label={acc.api_key_mask ? <MaskedSecret masked={acc.api_key_mask} /> : <span className="muted">未配置掩码</span>}
                hint="保存在站点本地，中控台不保存也不回显明文。"
              >
                {canWrite && (
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={busy}
                    onClick={() => {
                      setNewKey("");
                      setReplaceError("");
                      setReplaceOpen(true);
                    }}
                  >
                    替换 Key
                  </Button>
                )}
              </InsetRow>
            </InsetGroup>
          </div>
        )}
      </FormSection>

      <FormSection title="网络出口" description="官号建议固定出口 IP，避免风控。">
        <FormGrid cols={2}>
          <DirtyField tracker={tracker} fieldKey="proxy_name" label="代理">
            <Select
              name="proxy_name"
              defaultValue={acc.proxy_name ?? "直连"}
              disabled={!canWrite || busy}
              onChange={e => setField("proxy_name", e.target.value, acc.proxy_name ?? "直连")}
            >
              {[...new Set([acc.proxy_name ?? "直连", ...proxyOptions])].map(opt => (
                <option key={opt} value={opt}>{opt}</option>
              ))}
            </Select>
          </DirtyField>

          <DirtyField tracker={tracker} fieldKey="tls_fingerprint" label="TLS 指纹">
            <Select
              name="tls_fingerprint"
              defaultValue={acc.tls_fingerprint ?? "默认"}
              disabled={!canWrite || busy}
              onChange={e => setField("tls_fingerprint", e.target.value, acc.tls_fingerprint ?? "默认")}
            >
              {[...new Set([acc.tls_fingerprint ?? "默认", ...tlsOptions])].map(opt => (
                <option key={opt} value={opt}>{opt}</option>
              ))}
            </Select>
          </DirtyField>
        </FormGrid>

        <DirtyField tracker={tracker} fieldKey="note" label="备注">
          <Input
            name="note"
            defaultValue={acc.note}
            placeholder="例如：主力账号，勿随意停用"
            disabled={!canWrite || busy}
            onChange={e => setField("note", e.currentTarget.value, acc.note)}
          />
        </DirtyField>
      </FormSection>

      <StepUpDialog
        open={replaceOpen}
        title="替换 API Key"
        description={`新密钥将直接由 ${detail.site_name} 的 Gate 写入本机官方接口；明文只在本次提交中使用，不保存到中控台，也不回显。`}
        confirmLabel="验证并替换"
        requireTotp
        busy={replaceBusy}
        error={replaceError}
        onClose={() => {
          setNewKey("");
          setReplaceError("");
          setReplaceOpen(false);
        }}
        onConfirm={handleConfirmReplaceKey}
      >
        <div className="field">
          <span className="field-label">新的 API Key 明文</span>
          <PasswordInput
            name="new_api_key"
            autoComplete="off"
            value={newKey}
            onChange={e => setNewKey(e.currentTarget.value)}
            placeholder="输入新的上游 API Key"
            required
          />
        </div>
      </StepUpDialog>
    </div>
  );
}
