import {useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {empty, proxyRow} from "@/schemas";
import {useAction, useResource} from "@/lib/requests";
import {usePageAccess} from "@/app/page-access";
import {count, dateInputValue, enumLabel} from "@/lib/format";
import {
  Button,
  ConfirmDialog,
  DatePicker,
  EntityLink,
  Field,
  Form,
  FormGrid,
  FormSection,
  Input,
  InsetGroup,
  InsetRow,
  MetricStrip,
  PasswordInput,
  ProxySelect,
  Resource,
  SaveBar,
  Select,
  Switch,
  expiryDatePresets,
  platformLabel,
  toast,
  useSiteKey,
  withSiteKey,
} from "@/ui";
import {type ProxyRow} from "@/features/pool/shared";

const proxyStatsSchema = z.object({
  total_accounts: z.number(),
  active_accounts: z.number(),
  total_requests: z.number(),
  success_rate: z.number(),
  average_latency: z.number(),
});

export function ProxyInspector({
  id,
  revision,
  onChanged,
  onDeleted,
}: {
  id: number;
  revision: number;
  onChanged: () => void;
  onDeleted: () => void;
}) {
  const siteKey = useSiteKey();
  const detailPath = withSiteKey(`/admin/proxies/${id}`, siteKey);
  const statsPath = withSiteKey(`/admin/proxies/${id}/stats`, siteKey);
  const linkedPath = withSiteKey(`/admin/proxies/${id}/accounts`, siteKey);
  const detail = useResource(() => api(detailPath, proxyRow), detailPath, true, revision);
  const stats = useResource(() => api(statsPath, proxyStatsSchema), statsPath, true, revision);
  const linked = useResource(
    () => api(linkedPath, z.array(z.object({id: z.number(), name: z.string(), platform: z.string()}))),
    linkedPath,
    true,
    revision,
  );
  const [confirmDelete, setConfirmDelete] = useState(false);
  const del = useAction();

  return (
    <Resource state={detail}>
      {px => (
        <>
          {stats?.value && (
            <MetricStrip
              items={[
                {id: "reqs", label: "总请求", value: count.format(stats.value.total_requests)},
                {id: "rate", label: "成功率", value: `${stats.value.success_rate.toFixed(1)}%`, tone: stats.value.success_rate >= 95 ? "ok" : stats.value.success_rate >= 80 ? "warn" : "bad"},
                {id: "lat", label: "平均延迟", value: `${Math.round(stats.value.average_latency)} ms`},
                {id: "accs", label: "活跃 / 挂载", value: `${stats.value.active_accounts} / ${stats.value.total_accounts}`},
              ]}
            />
          )}
          <ProxyEditForm
            key={`${px.id}-${px.updated_at ?? revision}`}
            px={px}
            revision={revision}
            onSaved={() => {
              toast(`代理「${px.name}」已保存`);
              onChanged();
            }}
            onRequestDelete={() => { del.clearError(); setConfirmDelete(true); }}
          />
          <InsetGroup title={`挂载在此代理的账号 (${linked?.value?.length ?? 0})`}>
            {(linked?.value ?? []).length ? (
              (linked?.value ?? []).map(a => (
                <InsetRow key={a.id} label={a.name} hint={enumLabel(a.platform, platformLabel(a.platform))}>
                  <EntityLink kind="account" id={a.id} label="查看账号" />
                </InsetRow>
              ))
            ) : (
              <InsetRow label="暂无关联账号" />
            )}
          </InsetGroup>
          <ConfirmDialog
            open={confirmDelete}
            title="删除代理节点"
            description={`确定删除代理「${px.name}」吗？`}
            confirm="删除"
            busy={del.busy}
            error={del.error}
            onClose={() => { del.clearError(); setConfirmDelete(false); }}
            onConfirm={() => void del.run(async () => {
              await api(withSiteKey(`/admin/proxies/${px.id}`, siteKey), empty, "DELETE");
              setConfirmDelete(false);
              toast(`已删除代理「${px.name}」`);
              onDeleted();
            })}
          />
        </>
      )}
    </Resource>
  );
}

function ProxyEditForm({
  px,
  revision,
  onSaved,
  onRequestDelete,
}: {
  px: ProxyRow;
  revision: number;
  onSaved: () => void;
  onRequestDelete: () => void;
}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("proxies", siteKey).can("write");
  const save = useAction();
  const initialExpires = dateInputValue(px.expires_at);
  const initialBackup = px.backup_proxy_id ? String(px.backup_proxy_id) : "";
  const initialFallback = px.fallback_mode || "none";
  const initialWarnDays = String(px.expiry_warn_days ?? 0);

  const [name, setName] = useState(px.name);
  const [protocol, setProtocol] = useState<ProxyRow["protocol"]>(px.protocol);
  const [host, setHost] = useState(px.host);
  const [port, setPort] = useState(String(px.port));
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [fallbackMode, setFallbackMode] = useState(initialFallback);
  const [backupID, setBackupID] = useState(initialBackup);
  const [active, setActive] = useState(px.status === "active");
  const [clearAuth, setClearAuth] = useState(false);
  const [expiresDate, setExpiresDate] = useState(initialExpires);
  const [expiryWarnDays, setExpiryWarnDays] = useState(initialWarnDays);

  const isDirty =
    name !== px.name ||
    protocol !== px.protocol ||
    host !== px.host ||
    port !== String(px.port) ||
    active !== (px.status === "active") ||
    fallbackMode !== initialFallback ||
    backupID !== initialBackup ||
    username !== "" ||
    password !== "" ||
    clearAuth ||
    expiresDate !== initialExpires ||
    expiryWarnDays !== initialWarnDays;

  function resetForm() {
    setName(px.name);
    setProtocol(px.protocol);
    setHost(px.host);
    setPort(String(px.port));
    setUsername("");
    setPassword("");
    setFallbackMode(initialFallback);
    setBackupID(initialBackup);
    setActive(px.status === "active");
    setClearAuth(false);
    setExpiresDate(initialExpires);
    setExpiryWarnDays(initialWarnDays);
    save.clearError();
  }

  return (
    <Form
      busy={save.busy}
      onSubmit={() => void save.run(async () => {
        const trimmedName = name.trim();
        if (!trimmedName) throw new Error("请填写代理名称");
        if (trimmedName.length > 100) throw new Error("代理名称不能超过 100 个字符");
        const trimmedHost = host.trim();
        if (!trimmedHost) throw new Error("请填写主机地址");
        if (trimmedHost.length > 255) throw new Error("主机地址不能超过 255 个字符");
        const portNum = Number(port.trim());
        if (!port.trim() || !Number.isInteger(portNum) || portNum < 1 || portNum > 65535) {
          throw new Error("端口需为 1–65535 之间的整数");
        }
        const warnRaw = expiryWarnDays.trim();
        const warnNum = warnRaw === "" ? 0 : Number(warnRaw);
        if (!Number.isInteger(warnNum) || warnNum < 0) {
          throw new Error("提前预警天数需为大于等于 0 的整数");
        }
        if (fallbackMode === "proxy" && !backupID) {
          throw new Error("请选择备用代理节点");
        }
        let expEpoch: number | undefined;
        if (expiresDate) {
          const ms = Date.parse(expiresDate + "T23:59:59Z");
          if (Number.isNaN(ms)) throw new Error("到期日期格式无效");
          expEpoch = Math.floor(ms / 1000);
        }
        await api(withSiteKey(`/admin/proxies/${px.id}`, siteKey), proxyRow, "PUT", {
          name: trimmedName,
          protocol,
          host: trimmedHost,
          port: portNum,
          status: active ? "active" : "inactive",
          fallback_mode: fallbackMode,
          ...(fallbackMode === "proxy" && backupID ? {backup_proxy_id: Number(backupID)} : {clear_backup_proxy_id: true}),
          ...(!clearAuth && username ? {username} : {}),
          ...(!clearAuth && password ? {password} : {}),
          ...(clearAuth ? {clear_auth: true} : {}),
          ...(expEpoch ? {expires_at: expEpoch} : px.expires_at ? {clear_expires: true} : {}),
          expiry_warn_days: warnNum,
        });
        setUsername("");
        setPassword("");
        setClearAuth(false);
        onSaved();
      })}
    >
      <FormSection title="连接与协议设置">
        <InsetRow label="启用代理"><Switch hideLabel label="启用代理" disabled={!canWrite} checked={active} onChange={setActive} /></InsetRow>
        <Field label="名称"><Input required maxLength={100} disabled={!canWrite} value={name} onChange={e => setName(e.target.value)} /></Field>
        <Field label="协议">
          <div className="row-field">
            <Select value={protocol} disabled={!canWrite} onChange={e => setProtocol(e.target.value as ProxyRow["protocol"])}>
              <option value="http">HTTP</option>
              <option value="https">HTTPS</option>
              <option value="socks5">SOCKS5</option>
              <option value="socks5h">SOCKS5H</option>
            </Select>
          </div>
        </Field>
        <FormGrid cols={2}>
          <Field label="主机地址"><Input required maxLength={255} disabled={!canWrite} value={host} onChange={e => setHost(e.target.value)} placeholder="127.0.0.1" /></Field>
          <Field label="端口"><Input required type="number" min="1" max="65535" disabled={!canWrite} value={port} onChange={e => setPort(e.target.value)} /></Field>
        </FormGrid>
      </FormSection>

      <FormSection title="故障回退与认证更新">
        <Field label="故障回退策略">
          <div className="row-field">
            <Select value={fallbackMode} disabled={!canWrite} onChange={e => setFallbackMode(e.target.value)}>
              <option value="none">不回退</option>
              <option value="direct">回退直连</option>
              <option value="proxy">切换备用代理</option>
            </Select>
          </div>
        </Field>
        {fallbackMode === "proxy" && (
          <Field label="选择备用代理">
            <ProxySelect value={backupID} excludeID={px.id} placeholder="选择备用代理节点" revision={revision} onChange={setBackupID} />
          </Field>
        )}
        {canWrite && (
          <FormGrid>
            <Field label="新用户名">
              <Input
                disabled={clearAuth}
                value={clearAuth ? "" : username}
                onChange={e => setUsername(e.target.value)}
                placeholder={px.has_auth ? "留空保留原认证" : "选填"}
              />
            </Field>
            <Field label="新密码">
              <PasswordInput
                disabled={clearAuth}
                toggleLabel="代理密码"
                autoComplete="new-password"
                value={clearAuth ? "" : password}
                onChange={e => setPassword(e.target.value)}
                placeholder={px.has_auth ? "留空保留原认证" : "选填"}
              />
            </Field>
          </FormGrid>
        )}
        {canWrite && px.has_auth && (
          <InsetRow label="清除已有代理认证">
            <Switch
              hideLabel
              label="清除代理认证"
              checked={clearAuth}
              onChange={next => {
                setClearAuth(next);
                if (next) { setUsername(""); setPassword(""); }
              }}
            />
          </InsetRow>
        )}
      </FormSection>

      <FormSection title="有效期与到期提醒">
        <FormGrid>
          <Field label="到期日期（可选）"><DatePicker value={expiresDate} placeholder="永不过期" presets={expiryDatePresets} onChange={canWrite ? setExpiresDate : () => {}} /></Field>
          <Field label="提前预警天数"><Input type="number" min="0" disabled={!canWrite} value={expiryWarnDays} onChange={e => setExpiryWarnDays(e.target.value)} /></Field>
        </FormGrid>
      </FormSection>

      {canWrite && (
        <InsetGroup title="危险操作">
          <InsetRow label="删除该代理节点" hint="仍被账号挂载的代理会被服务端拒绝删除">
            <Button type="button" variant="destructive" size="sm" onClick={onRequestDelete}>删除代理</Button>
          </InsetRow>
        </InsetGroup>
      )}

      {canWrite && (
        <SaveBar
          dirty={isDirty}
          busy={save.busy}
          error={save.error}
          submitLabel="保存代理"
          onReset={resetForm}
        />
      )}
    </Form>
  );
}
