import {useState, type MutableRefObject} from "react";
import {
  Badge,
  Button,
  FormGrid,
  FormSection,
  Input,
  InsetGroup,
  InsetRow,
  PasswordInput,
  Select,
  StepUpDialog,
  type DirtyTracker,
} from "@/ui";
import type {FleetAccountDetail} from "@/schemas/fleet-supply";
import {DirtyField} from "./command-status";

const DEFAULT_PLATFORMS = ["openai", "anthropic", "gemini", "grok"];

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
  const ov = detail.overview;
  const [replaceOpen, setReplaceOpen] = useState(false);
  const [newKey, setNewKey] = useState("");
  const [replaceError, setReplaceError] = useState("");
  const [replaceBusy, setReplaceBusy] = useState(false);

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
        description={`修改后由 ${ov.site_name} 的 Gate 调官方接口写入。`}
      >
        <FormGrid cols={2}>
          <DirtyField tracker={tracker} fieldKey="name" label="显示名称">
            <Input
              name="name"
              defaultValue={ov.name}
              disabled={!canWrite || busy}
              onChange={e => setField("name", e.currentTarget.value, ov.name)}
            />
          </DirtyField>

          <DirtyField tracker={tracker} fieldKey="platform" label="平台">
            <Select
              name="platform"
              defaultValue={acc.platform}
              disabled={!canWrite || busy}
              onChange={e => setField("platform", e.target.value, acc.platform)}
            >
              {[...new Set([acc.platform, ...DEFAULT_PLATFORMS].filter(Boolean))].map(plat => (
                <option key={plat} value={plat}>{plat}</option>
              ))}
            </Select>
          </DirtyField>
        </FormGrid>

        <InsetGroup title="连接摘要">
          <InsetRow label="账号类型">
            <Badge variant="tag">{acc.account_type || (acc.official ? "官号" : "中转")}</Badge>
          </InsetRow>
          <InsetRow label="上游域名">
            <span className="code-mono">{acc.upstream_host || "未知"}</span>
          </InsetRow>
        </InsetGroup>

        {acc.official ? (
          <InsetGroup title="授权方式">
            <InsetRow label="OAuth 官号" hint="授权凭证保存在站点本机，中控台不保存也不回显明文。">
              {canWrite && (
                <Button size="sm" variant="outline" disabled={busy} onClick={onReauthorize}>
                  重新授权
                </Button>
              )}
            </InsetRow>
          </InsetGroup>
        ) : (
          <InsetGroup title="API Key">
            <InsetRow label="凭证状态" hint="保存在站点本地，中控台不保存也不回显明文。">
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
        )}
      </FormSection>

      <StepUpDialog
        open={replaceOpen}
        title="替换 API Key"
        description={`新密钥将直接由 ${ov.site_name} 的 Gate 写入本机官方接口；明文只在本次提交中使用，不保存到中控台，也不回显。`}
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
