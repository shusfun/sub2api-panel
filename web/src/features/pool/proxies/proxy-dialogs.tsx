import {useId, useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {proxyImportResultSchema, proxyRow} from "@/schemas";
import {useAction} from "@/lib/requests";
import {
  Badge,
  Button,
  DatePicker,
  ErrorLine,
  Feedback,
  Field,
  FilePicker,
  Form,
  FormGrid,
  Input,
  InsetGroup,
  InsetRow,
  Overlay,
  PasswordInput,
  ProxySelect,
  Select,
  StepUpDialog,
  Textarea,
  expiryDatePresets,
  useSiteKey,
  withSiteKey,
} from "@/ui";
import {type ProxyRow} from "@/features/pool/shared";

const proxyImportItemSchema = z.object({
  name: z.string().trim().min(1).max(100),
  protocol: z.enum(["http", "https", "socks5", "socks5h"]),
  host: z.string().trim().min(1).max(255),
  port: z.number().int().min(1).max(65535),
  username: z.string().optional(),
  password: z.string().optional(),
  status: z.enum(["active", "inactive", "expired"]).optional(),
  expires_at: z.number().int().nonnegative().nullish(),
  fallback_mode: z.enum(["none", "proxy", "direct", ""]).optional(),
  expiry_warn_days: z.number().int().nonnegative().optional(),
  has_auth: z.boolean().optional(),
});

const proxyImportSchema = z.object({
  type: z.literal("sub2api-data").optional(),
  version: z.literal(1).optional(),
  exported_at: z.string().optional(),
  proxies: z.array(proxyImportItemSchema).min(1).max(100),
});

type ParsedProxyImportItem = Omit<z.infer<typeof proxyImportItemSchema>, "has_auth" | "expires_at" | "fallback_mode"> & {
  expires_at?: number;
  fallback_mode?: "none" | "proxy" | "direct";
};

function parsePort(raw: string): number {
  const trimmed = raw.trim();
  if (!trimmed) throw new Error("请填写端口（1–65535 的整数）");
  const n = Number(trimmed);
  if (!Number.isInteger(n) || n < 1 || n > 65535) {
    throw new Error("端口需为 1–65535 之间的整数");
  }
  return n;
}

function parseWarnDays(raw: string): number {
  const trimmed = raw.trim();
  if (!trimmed) return 0;
  const n = Number(trimmed);
  if (!Number.isInteger(n) || n < 0) {
    throw new Error("提前预警天数需为大于等于 0 的整数");
  }
  return n;
}

export function CreateProxyDialog({open, revision, onClose, onCreated}: {open: boolean; revision: number; onClose: () => void; onCreated: (px: ProxyRow) => void}) {
  const siteKey = useSiteKey();
  const formID = useId();
  const [backupID, setBackupID] = useState("");
  const [mode, setMode] = useState("none");
  const op = useAction();

  return (
    <Overlay open={open} title="添加代理出口" onClose={onClose} busy={op.busy} footer={
      <>
        <Button variant="outline" onClick={onClose}>取消</Button>
        <Button type="submit" form={formID} busy={op.busy}>添加代理</Button>
      </>
    }>
      <Form id={formID}
        busy={op.busy}
        onSubmit={e => {
          const fd = new FormData(e.currentTarget);
          const user = String(fd.get("username") ?? "").trim();
          const pass = String(fd.get("password") ?? "");
          void op.run(async () => {
            const name = String(fd.get("name") ?? "").trim();
            if (!name) throw new Error("请填写节点名称");
            if (name.length > 100) throw new Error("节点名称不能超过 100 个字符");
            const host = String(fd.get("host") ?? "").trim();
            if (!host) throw new Error("请填写主机地址");
            if (host.length > 255) throw new Error("主机地址不能超过 255 个字符");
            const port = parsePort(String(fd.get("port") ?? ""));
            const warnDays = parseWarnDays(String(fd.get("expiry_warn_days") ?? ""));
            if (mode === "proxy" && !backupID) throw new Error("请选择备用代理节点");
            const expRaw = String(fd.get("expires_date") ?? "").trim();
            let expEpoch: number | undefined;
            if (expRaw) {
              const ms = Date.parse(expRaw + "T23:59:59Z");
              if (Number.isNaN(ms)) throw new Error("到期日期格式无效");
              expEpoch = Math.floor(ms / 1000);
            }
            const created = await api(withSiteKey("/admin/proxies", siteKey), proxyRow, "POST", {
              name,
              protocol: String(fd.get("protocol") ?? "http"),
              host,
              port,
              ...(user ? {username: user} : {}),
              ...(pass ? {password: pass} : {}),
              fallback_mode: mode,
              ...(mode === "proxy" && backupID ? {backup_proxy_id: Number(backupID)} : {}),
              ...(expEpoch ? {expires_at: expEpoch} : {}),
              ...(warnDays > 0 ? {expiry_warn_days: warnDays} : {}),
            });
            onCreated(created);
          });
        }}
      >
        <FormGrid>
          <Field label="节点名称"><Input name="name" required maxLength={100} placeholder="东京住宅出口 01" /></Field>
          <Field label="协议">
            <Select name="protocol" defaultValue="http">
              <option value="http">HTTP</option>
              <option value="https">HTTPS</option>
              <option value="socks5">SOCKS5</option>
              <option value="socks5h">SOCKS5H</option>
            </Select>
          </Field>
          <Field label="主机地址"><Input name="host" required maxLength={255} placeholder="127.0.0.1" /></Field>
          <Field label="端口"><Input name="port" type="number" min="1" max="65535" defaultValue="8080" required /></Field>
          <Field label="认证用户名（可选）"><Input name="username" autoComplete="off" /></Field>
          <Field label="认证密码（可选）"><PasswordInput name="password" toggleLabel="代理密码" autoComplete="new-password" /></Field>
          <Field label="故障回退">
            <Select value={mode} onChange={event => setMode(event.target.value)}>
              <option value="none">不回退</option>
              <option value="direct">直连</option>
              <option value="proxy">备用代理</option>
            </Select>
          </Field>
          {mode === "proxy" && <Field label="备用代理"><ProxySelect value={backupID} revision={revision} placeholder="选择备用代理节点" onChange={setBackupID} /></Field>}
          <Field label="到期日期（可选）"><DatePicker name="expires_date" placeholder="永不过期" presets={expiryDatePresets} /></Field>
          <Field label="提前预警天数"><Input name="expiry_warn_days" type="number" min="0" defaultValue="0" /></Field>
        </FormGrid>
        <ErrorLine value={op.error} />
      </Form>
    </Overlay>
  );
}

export function PasteProxiesDialog({onClose, onImported}: {onClose: () => void; onImported: (message: string) => void}) {
  const siteKey = useSiteKey();
  const formID = useId();
  const action = useAction();
  const [text, setText] = useState("");
  const [preview, setPreview] = useState<ParsedProxyImportItem[] | null>(null);

  if (preview) {
    return (
      <StepUpDialog
        open
        title="确认批量创建代理"
        description={`将向当前站点创建 ${preview.length} 个代理节点，预览中不显示认证密码。`}
        actionLabel="创建代理"
        busy={action.busy}
        error={action.error}
        fieldErrors={action.fieldErrors}
        onClose={() => {
          action.clearError();
          setPreview(null);
        }}
        onConfirm={({totp}) => void action.run(async () => {
          const result = await api(
            withSiteKey("/admin/proxies/batch", siteKey),
            z.object({created: z.number(), skipped: z.number()}),
            "POST",
            {proxies: preview, ...(totp ? {totp} : {})},
          );
          onImported("已创建 " + result.created + " 条代理，跳过 " + result.skipped + " 条");
        })}
      >
        <InsetGroup title={`待创建代理（${preview.length}）`}>
          {preview.slice(0, 20).map((item, idx) => (
            <InsetRow
              key={`${item.protocol}-${item.host}-${item.port}-${idx}`}
              label={item.name}
              hint={`${item.protocol}://${item.host}:${item.port}`}
            >
              <Badge variant="soft" tone={item.username || item.password ? "info" : "neutral"}>
                {item.username || item.password ? "含认证" : "无认证"}
              </Badge>
            </InsetRow>
          ))}
          {preview.length > 20 && <InsetRow label={`其余 ${preview.length - 20} 条已省略预览`} />}
        </InsetGroup>
      </StepUpDialog>
    );
  }

  return <Overlay open title="粘贴代理地址" onClose={onClose} busy={action.busy} footer={<>
    <Button variant="outline" onClick={onClose}>取消</Button>
    <Button type="submit" form={formID} busy={action.busy}>预览并校验</Button>
  </>}>
    <Form id={formID} onSubmit={() => void action.run(async () => {
      const lines = [...new Set(text.split(/\r?\n/).map(line => line.trim()).filter(Boolean))];
      if (!lines.length || lines.length > 100) throw new Error("请输入 1–100 个代理地址");
      const proxies: ParsedProxyImportItem[] = lines.map((line, index) => {
        try {
          const url = new URL(line.includes("://") ? line : "http://" + line);
          const protocol = url.protocol.slice(0, -1) as "http" | "https" | "socks5" | "socks5h";
          const host = url.hostname.replace(/^\[|\]$/g, "");
          const port = Number(url.port || (protocol === "http" ? 80 : protocol === "https" ? 443 : 0));
          if (
            !["http", "https", "socks5", "socks5h"].includes(protocol) ||
            !host ||
            !Number.isInteger(port) ||
            port < 1 ||
            port > 65535 ||
            (url.pathname && url.pathname !== "/") ||
            url.search ||
            url.hash
          ) throw new Error();
          return {name: url.host, protocol, host, port, ...(url.username ? {username: decodeURIComponent(url.username)} : {}), ...(url.password ? {password: decodeURIComponent(url.password)} : {})};
        } catch {
          throw new Error("第 " + (index + 1) + " 行代理地址格式有误");
        }
      });
      setPreview(proxies);
    })}>
      <Field label="代理地址" hint="每行一个地址，IPv6 写成 [::1]:1080。"><Textarea required rows={7} value={text} onChange={event => setText(event.target.value)} placeholder="socks5://127.0.0.1:1080" /></Field>
      <ErrorLine value={action.error} />
    </Form>
  </Overlay>;
}

export function ImportProxiesDialog({open, onClose, onImported}: {open: boolean; onClose: () => void; onImported: (msg: string) => void}) {
  const siteKey = useSiteKey();
  const formID = useId();
  const [text, setText] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [preview, setPreview] = useState<ParsedProxyImportItem[] | null>(null);
  const op = useAction();

  const resetAndClose = () => {
    setPreview(null);
    setText("");
    setFiles([]);
    op.clearError();
    onClose();
  };

  if (preview) {
    return (
      <StepUpDialog
        open={open}
        title="确认导入代理节点"
        description={`将通过官方代理导入接口写入 ${preview.length} 条代理配置，重复节点将自动复用。预览中不显示认证密码。`}
        actionLabel="导入代理"
        busy={op.busy}
        error={op.error}
        fieldErrors={op.fieldErrors}
        onClose={() => {
          op.clearError();
          setPreview(null);
        }}
        onConfirm={({totp}) => void op.run(async () => {
          const res = await api(
            withSiteKey("/admin/proxies/import", siteKey),
            proxyImportResultSchema,
            "POST",
            {proxies: preview, ...(totp ? {totp} : {})},
          );
          const parts = [`新增 ${res.proxy_created} 条`, `复用 ${res.proxy_reused} 条`];
          if (res.proxy_failed > 0) parts.push(`失败 ${res.proxy_failed} 条`);
          resetAndClose();
          onImported(`导入完成：${parts.join("，")}`);
        })}
      >
        <InsetGroup title={`待导入代理（${preview.length}）`}>
          {preview.slice(0, 20).map((item, idx) => (
            <InsetRow
              key={`${item.name}-${idx}`}
              label={item.name}
              hint={`${item.protocol}://${item.host}:${item.port}${item.status ? ` · ${item.status}` : ""}`}
            >
              <Badge variant="soft" tone={item.username || item.password ? "info" : "neutral"}>
                {item.username || item.password ? "含认证" : "无认证"}
              </Badge>
            </InsetRow>
          ))}
          {preview.length > 20 && <InsetRow label={`其余 ${preview.length - 20} 条已省略预览`} />}
        </InsetGroup>
      </StepUpDialog>
    );
  }

  return (
    <Overlay open={open} title="批量导入代理 JSON" onClose={resetAndClose} busy={op.busy} footer={
      <>
        <Button variant="outline" onClick={resetAndClose}>取消</Button>
        <Button type="submit" form={formID} busy={op.busy}>预览并校验</Button>
      </>
    }>
      <Form id={formID}
        busy={op.busy}
        onSubmit={() => void op.run(async () => {
          let json: unknown;
          try {
            json = JSON.parse(text);
          } catch {
            throw new Error("JSON 格式无效，需包含 1–100 条 proxies 数组。");
          }
          const parsed = proxyImportSchema.safeParse(json);
          if (!parsed.success) throw new Error("JSON 格式无效，需包含 1–100 条 proxies 数组。");
          const missing = parsed.data.proxies.filter(proxy => proxy.has_auth && (!proxy.username || proxy.password === undefined));
          if (missing.length) throw new Error("有 " + missing.length + " 条代理缺少认证字段。请补录 username 和 password 后重新导入。");
          const proxies: ParsedProxyImportItem[] = parsed.data.proxies.map(({has_auth: _hasAuth, expires_at, fallback_mode, status, ...proxy}) => ({
            ...proxy,
            ...(status === "expired" ? {status: "inactive"} : status ? {status} : {}),
            ...(typeof expires_at === "number" ? {expires_at} : {}),
            ...(fallback_mode ? {fallback_mode} : {}),
          }));
          setPreview(proxies);
        })}
      >
        <Feedback>支持本面板导出的 sub2api-data 脱敏文件或包含 proxies 数组的 JSON。校验通过后预览并确认导入。</Feedback>
        <Field label="选择 JSON 文件">
          <FilePicker
            accept="application/json,.json"
            maxBytes={5 * 1024 * 1024}
            hint="选择导出的 proxies.json 自动读取内容"
            value={files}
            onChange={picked => {
              setFiles(picked);
              const f = picked[0];
              if (f) void f.text().then(setText);
            }}
          />
        </Field>
        <Field label="代理 JSON 内容" hint="从本面板导出的配置已脱敏。有认证的代理需要补录用户名和密码。">
          <Textarea rows={6} required value={text} onChange={e => setText(e.target.value)} placeholder='{"proxies":[{"name":"JP-01","protocol":"socks5","host":"127.0.0.1","port":1080}]}' />
        </Field>
        <ErrorLine value={op.error} />
      </Form>
    </Overlay>
  );
}
