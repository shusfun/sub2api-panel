import {useId, useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {accountBatchCreateResultSchema} from "@/schemas";
import {useAction} from "@/lib/requests";
import {
  Badge,
  Button,
  ErrorLine,
  Feedback,
  Field,
  FilePicker,
  Form,
  InsetGroup,
  InsetRow,
  Overlay,
  StepUpDialog,
  Textarea,
  toast,
  useSiteKey,
  withSiteKey,
} from "@/ui";

const accountCreateItemSchema = z.object({
  name: z.string().trim().min(1).max(100),
  notes: z.string().optional(),
  platform: z.string().trim().min(1),
  type: z.enum(["oauth", "setup-token", "apikey", "upstream", "bedrock", "service_account"]),
  credentials: z.record(z.unknown()).refine(obj => Object.keys(obj).length > 0, "credentials 不能为空"),
  proxy_id: z.number().int().positive().optional(),
  group_ids: z.array(z.number().int().positive()).max(100).optional(),
  concurrency: z.number().int().min(0).max(10000).optional(),
  priority: z.number().int().min(-1000).max(10000).optional(),
  rate_multiplier: z.number().min(0).optional(),
  expires_at: z.number().int().optional(),
  auto_pause_on_expired: z.boolean().optional(),
  confirm_mixed_channel_risk: z.boolean().optional(),
});

const batchCreatePayloadSchema = z.object({
  accounts: z.array(accountCreateItemSchema).min(1).max(100),
});

type ParsedAccountItem = z.infer<typeof accountCreateItemSchema>;

export function BatchCreateAccountsDialog({
  open,
  onClose,
  onCreated,
}: {
  open: boolean;
  onClose: () => void;
  onCreated: () => void;
}) {
  const siteKey = useSiteKey();
  const formID = useId();
  const action = useAction();
  const [text, setText] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [preview, setPreview] = useState<ParsedAccountItem[] | null>(null);

  const resetAndClose = () => {
    setPreview(null);
    setText("");
    setFiles([]);
    action.clearError();
    onClose();
  };

  if (preview) {
    return (
      <StepUpDialog
        open={open}
        title="确认批量创建上游账号"
        description={`将向当前站点提交 ${preview.length} 个上游账号。凭据字段仅透传至站点 Gate 本机写入，预览中不展示明文密钥。`}
        actionLabel="批量创建"
        busy={action.busy}
        error={action.error}
        fieldErrors={action.fieldErrors}
        onClose={() => {
          action.clearError();
          setPreview(null);
        }}
        onConfirm={({totp}) => {
          void action.run(async () => {
            const res = await api(
              withSiteKey("/admin/accounts/batch", siteKey),
              accountBatchCreateResultSchema,
              "POST",
              {accounts: preview, ...(totp ? {totp} : {})},
            );
            onCreated();
            const summary = `批量创建完成：成功 ${res.success} 个` + (res.failed ? `，失败 ${res.failed} 个` : "");
            if (res.failed > 0) {
              const failedNames = res.results
                .filter(item => !item.success)
                .slice(0, 5)
                .map(item => `${item.name}（${item.error || "create_failed"}）`)
                .join("、");
              toast(failedNames ? `${summary}：${failedNames}` : summary, "warn");
            } else {
              toast(summary, "success");
            }
            resetAndClose();
          });
        }}
      >
        <InsetGroup title={`待创建账号（${preview.length}）`}>
          {preview.slice(0, 20).map((item, idx) => (
            <InsetRow
              key={`${item.name}-${idx}`}
              label={item.name}
              hint={`${item.platform} · ${item.type}${item.group_ids?.length ? ` · ${item.group_ids.length} 个分组` : ""}`}
            >
              <Badge variant="soft" tone="info">待创建</Badge>
            </InsetRow>
          ))}
          {preview.length > 20 && (
            <InsetRow label={`其余 ${preview.length - 20} 个账号已省略预览`} />
          )}
        </InsetGroup>
      </StepUpDialog>
    );
  }

  return (
    <Overlay
      open={open}
      title="批量创建上游账号"
      onClose={resetAndClose}
      busy={action.busy}
      footer={
        <>
          <Button variant="outline" disabled={action.busy} onClick={resetAndClose}>取消</Button>
          <Button type="submit" form={formID} busy={action.busy}>预览并校验</Button>
        </>
      }
    >
      <Form
        id={formID}
        busy={action.busy}
        onSubmit={() => {
          void action.run(async () => {
            let raw: unknown;
            try {
              raw = JSON.parse(text);
            } catch {
              throw new Error("JSON 格式无效，请提供包含 1–100 条 accounts 数组的 JSON。");
            }
            const parsed = batchCreatePayloadSchema.safeParse(raw);
            if (!parsed.success) {
              throw new Error("账号数据校验失败：需包含 1–100 条有效 accounts 记录，且每项须含 name、platform、type 与非空 credentials。");
            }
            setPreview(parsed.data.accounts);
          });
        }}
      >
        <Feedback>上传或粘贴包含 accounts 数组的 JSON 文件，校验通过后预览并确认执行。</Feedback>
        <Field label="选择 JSON 文件">
          <FilePicker
            accept="application/json,.json"
            maxBytes={512 * 1024}
            hint="最大 512 KiB，最多 100 个账号"
            value={files}
            onChange={picked => {
              setFiles(picked);
              const f = picked[0];
              if (f) void f.text().then(setText);
            }}
          />
        </Field>
        <Field label="账号 JSON 内容">
          <Textarea
            rows={7}
            required
            value={text}
            onChange={e => setText(e.target.value)}
            placeholder='{"accounts":[{"name":"openai-01","platform":"openai","type":"apikey","credentials":{"api_key":"sk-..."}}]}'
          />
        </Field>
        <ErrorLine value={action.error} />
      </Form>
    </Overlay>
  );
}
