import {useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {enumLabel} from "@/lib/format";
import {ledgerProbeResult, type LedgerAccountSeries, type LedgerProbeResult} from "@/schemas/ledger";
import {useAction, useResource} from "@/lib/requests";
import {Button, ErrorLine, Field, Form, FormSection, Input, InsetRow, PasswordInput, Resource, Select, Switch, Toolbar, toast, useSiteKey, withSiteKey} from "@/ui";
import {type AccountRow} from "@/features/pool/shared";
import {balancePlatforms} from "./account-helpers";

const balanceSettingsSchema = z.object({
  enabled: z.boolean(),
  provider: z.string(),
  base_url: z.string(),
  configured: z.boolean(),
  has_account_key: z.boolean().optional().default(false),
});

function originFromURL(raw?: string | null) {
  if (!raw) return "";
  try {
    const parsed = new URL(raw);
    return parsed.protocol === "https:" ? parsed.origin : "";
  } catch {
    return "";
  }
}

const hostedProviders = new Set(["sub2api", "newapi", "oneapi"]);
const newApiScopes = ["profile:read", "usage:read", "wallet:read"];

// 接入引导（取代旧的 AccountBalanceSettings）：
//   1. POST /admin/ledger/probe {url}：探测上游类型，按结果预选 provider 并带出令牌页；
//   2. PUT  /admin/accounts/{id}/balance-settings {enabled, provider, base_url, api_key, access_token, upstream_user_id}：
//      后端先试采一次，失败返回 502 且不保存；provider 与地址未变时，密钥和访问令牌留空沿用旧值；
//   3. POST /admin/accounts/{id}/balance-settings：立即查询。
export function AccountLedgerConnect({account: acc, connection, revision, autoExpand, onChanged}: {account: AccountRow; connection: LedgerAccountSeries["connection"]; revision: number; autoExpand?: boolean; onChanged: () => void}) {
  const siteKey = useSiteKey();
  const path = withSiteKey(`/admin/accounts/${acc.id}/balance-settings`, siteKey);
  const settings = useResource(() => api(path, balanceSettingsSchema), path, true, revision);
  return <Resource state={settings}>{value => <ConnectEditor key={revision} path={path} value={value} account={acc} connection={connection} autoExpand={autoExpand} onChanged={onChanged} />}</Resource>;
}

function ConnectEditor({value, path, account: acc, connection, onChanged}: {value: z.infer<typeof balanceSettingsSchema>; path: string; account: AccountRow; connection: LedgerAccountSeries["connection"]; autoExpand?: boolean; onChanged: () => void}) {
  const [provider, setProvider] = useState(value.provider || connection.provider || (balancePlatforms.has(acc.platform) ? acc.platform : "sub2api"));
  const [address, setAddress] = useState(value.base_url || connection.base_url || originFromURL(acc.base_url));
  const [key, setKey] = useState("");
  const [accessToken, setAccessToken] = useState("");
  const [userID, setUserID] = useState("");
  const [probed, setProbed] = useState<LedgerProbeResult>();
  const save = useAction();
  const toggle = useAction();
  const probe = useAction();

  const configured = value.configured;
  const enabled = value.enabled;
  const hosted = hostedProviders.has(provider);
  const newApi = provider === "newapi";
  const oneApi = provider === "oneapi";
  const needsAccessToken = oneApi || newApi;
  const unchanged = provider === value.provider && address === value.base_url;
  const tokenPage = probed?.token_page_url.startsWith("https://") ? probed.token_page_url : "";
  const canReuseAccountKey = !oneApi && value.has_account_key;

  function submitBody(nextEnabled: boolean) {
    const uid = Number(userID);
    if (newApi && accessToken.trim() !== "" && (!Number.isInteger(uid) || uid < 1)) throw new Error("New API 使用访问令牌时需要填写上游用户 ID（不小于 1 的整数）");
    return {
      enabled: nextEnabled,
      provider,
      base_url: hosted ? address : "",
      api_key: oneApi ? "" : key,
      ...(hosted && accessToken.trim() !== "" ? {access_token: accessToken.trim()} : {}),
      ...(newApi && userID.trim() !== "" ? {upstream_user_id: uid} : {}),
    };
  }

  return (
    <FormSection title={configured ? "上游账本配置" : "接入上游账本"}>
      <Form onSubmit={() => void save.run(async () => {
        const nextEnabled = configured ? enabled : true;
        await api(path, balanceSettingsSchema, "PUT", submitBody(nextEnabled));
        setKey("");
        setAccessToken("");
        setUserID("");
        toast(configured ? "余额查询配置已更新" : "上游账本已接入并启用");
        onChanged();
      })}>
        {configured && (
          <InsetRow label="定时查询余额" hint={enabled ? "已开启定时采样，切换即刻生效" : "已暂停定时采样，打开即刻恢复"}>
            <Switch
              hideLabel
              label="定时查询余额"
              checked={enabled}
              disabled={toggle.busy || save.busy}
              onChange={next => void toggle.run(async () => {
                await api(path, balanceSettingsSchema, "PUT", {
                  enabled: next,
                  provider: value.provider || provider,
                  base_url: hostedProviders.has(value.provider || provider) ? (value.base_url || address) : "",
                  api_key: "",
                });
                toast(next ? "已开启定时余额采样" : "已暂停定时余额采样");
                onChanged();
              })}
            />
          </InsetRow>
        )}
        {(!configured || enabled) && (
          <>
            <Field label="余额接口">
              <Select value={provider} onChange={event => setProvider(event.target.value)}>
                {balancePlatforms.has(acc.platform) && <option value={acc.platform}>{acc.platform === "kimi" ? "Kimi" : "DeepSeek"}</option>}
                <option value="sub2api">Sub2API</option>
                <option value="newapi">New API</option>
                <option value="oneapi">One API</option>
              </Select>
            </Field>
            {hosted && (
              <Field label="上游 HTTPS 地址" hint={probed ? `探测结果：${enumLabel(probed.type)}` : undefined}>
                <Input value={address} onChange={event => setAddress(event.target.value)} type="url" required />
              </Field>
            )}
            {needsAccessToken && (
              <>
                {newApi && tokenPage && (
                  <ol className="muted text-fine">
                    <li><a href={tokenPage} target="_blank" rel="noopener noreferrer">在新标签页打开令牌页</a></li>
                    <li>创建访问令牌，并勾选权限：{newApiScopes.map(scope => <code key={scope} className="code-mono"> {scope}</code>)}</li>
                    <li>把令牌和你在上游的用户 ID 填到下面</li>
                  </ol>
                )}
                <Field
                  label={oneApi ? "访问令牌" : "访问令牌（可选，查总钱包余额时填写）"}
                  hint={
                    connection.access_token_configured && unchanged
                      ? "已配置，留空沿用旧值"
                      : oneApi
                        ? "One API 仅支持使用访问令牌查询余额"
                        : undefined
                  }
                >
                  <PasswordInput
                    toggleLabel="访问令牌"
                    value={accessToken}
                    onChange={event => setAccessToken(event.target.value)}
                    autoComplete="new-password"
                    required={oneApi && !(connection.access_token_configured && unchanged)}
                    placeholder={
                      connection.access_token_configured && unchanged
                        ? "已配置，留空不改"
                        : oneApi
                          ? "输入 One API 访问令牌"
                          : "留空则直接用 API Key 查令牌额度"
                    }
                  />
                </Field>
                {newApi && (
                  <Field label="上游用户 ID" hint={connection.access_token_configured && unchanged ? "留空沿用旧值" : "填写访问令牌时必填"}>
                    <Input type="number" min="1" step="1" value={userID} onChange={event => setUserID(event.target.value)} />
                  </Field>
                )}
              </>
            )}
            {!oneApi && (
              <Field
                label={canReuseAccountKey ? "自定义查询密钥（可选）" : newApi ? "Key（可选，用于读取 Key 已用额度）" : "余额查询密钥"}
                hint={canReuseAccountKey ? "已自动复用账号保存的 API Key，留空直接点「保存并试采」即可" : undefined}
              >
                <PasswordInput toggleLabel="余额查询密钥" value={key} onChange={event => setKey(event.target.value)} autoComplete="new-password"
                  required={!newApi && !canReuseAccountKey && (!value.configured || !unchanged) && accessToken.trim() === ""}
                  placeholder={
                    value.configured && unchanged
                      ? "已配置，留空不改"
                      : canReuseAccountKey
                        ? "已自动复用账号已有 API Key（留空即可）"
                        : "输入已授权的上游密钥"
                  } />
              </Field>
            )}
          </>
        )}
        <Toolbar>
          {(!configured || enabled) && (
            <Button type="submit" size="sm" busy={save.busy}>
              {configured ? "保存更改并试采" : "试采并启用账本"}
            </Button>
          )}
          {(!configured || enabled) && hosted && (
            <Button type="button" size="sm" variant="outline" busy={probe.busy} onClick={() => void probe.run(async () => {
              const result = await api("/admin/ledger/probe", ledgerProbeResult, "POST", {url: address});
              setProbed(result);
              if (result.type !== "unknown") setProvider(result.type);
              if (result.origin) setAddress(result.origin);
            })}>探测上游</Button>
          )}
          {configured && enabled && (
            <Button type="button" size="sm" variant="outline" busy={save.busy} onClick={() => void save.run(async () => {
              await api(path, balanceSettingsSchema, "POST", {});
              toast("已刷新上游余额");
              onChanged();
            })}>立即查询</Button>
          )}
        </Toolbar>
        <ErrorLine value={save.error || toggle.error || probe.error} />
      </Form>
    </FormSection>
  );
}
