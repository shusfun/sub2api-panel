import {useId, useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {adminImageStorageConfigSchema, adminImageStorageStateSchema} from "@/schemas";
import {formatBytes} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {
  Button, Field, Form, FormGrid, Input, InsetGroup, InsetRow, PasswordInput, Resource, SaveBar, StepUpDialog, Switch, toast, useSiteKey, withSiteKey,
} from "@/ui";

const path = "/admin/backups/image-storage";
const BYTES_PER_MB = 1024 * 1024;

const configSchema = adminImageStorageConfigSchema;
const stateSchema = adminImageStorageStateSchema;
const testSchema = z.object({ok: z.boolean(), message: z.string().optional()});
type Config = z.infer<typeof configSchema>;
type Values = Omit<Config, "max_download_bytes"> & {max_download_mb: string; secret_access_key: string};

const textFields = [
  ["endpoint", "端点地址"], ["region", "存储区域"], ["bucket", "存储桶"], ["access_key_id", "访问密钥 ID"],
  ["prefix", "对象前缀"], ["public_base_url", "公开访问地址（可选）"],
] as const;

function bytesToMBString(bytes: number): string {
  if (!bytes || bytes <= 0) return "0";
  const mb = bytes / BYTES_PER_MB;
  return Number.isInteger(mb) ? String(mb) : String(Number(mb.toFixed(2)));
}

function mbStringToBytes(mbText: string): number {
  const num = Number(mbText);
  if (!Number.isFinite(num) || num <= 0) return 0;
  return Math.round(num * BYTES_PER_MB);
}

function toValues(config: Config): Values {
  return {
    enabled: config.enabled,
    reuse_backup_s3: config.reuse_backup_s3,
    bucket: config.bucket,
    prefix: config.prefix,
    public_base_url: config.public_base_url,
    presign_expiry_hours: config.presign_expiry_hours,
    max_download_mb: bytesToMBString(config.max_download_bytes),
    endpoint: config.endpoint,
    region: config.region,
    access_key_id: config.access_key_id,
    force_path_style: config.force_path_style,
    secret_access_key: "",
  };
}

export function ImageStorageSection({stepUp}: {stepUp: boolean}) {
  const siteKey = useSiteKey();
  const scopedPath = withSiteKey(path, siteKey);
  const state = useResource(() => api(scopedPath, stateSchema), scopedPath);
  return <Resource state={state}>{value => <ImageStorageForm initial={value.config} secretConfigured={value.secret_configured} stepUp={stepUp} />}</Resource>;
}

function ImageStorageForm({initial, secretConfigured, stepUp}: {initial: Config; secretConfigured: boolean; stepUp: boolean}) {
  const siteKey = useSiteKey();
  const scopedPath = withSiteKey(path, siteKey);
  const formID = useId();
  const [saved, setSaved] = useState(initial);
  const [hasSecret, setHasSecret] = useState(secretConfigured);
  const [values, setValues] = useState<Values>(() => toValues(initial));
  const [confirming, setConfirming] = useState(false);
  const action = useAction();
  const set = (patch: Partial<Values>) => setValues(prev => ({...prev, ...patch}));

  const maxDownloadBytes = mbStringToBytes(values.max_download_mb);
  const dirty =
    values.secret_access_key !== "" ||
    maxDownloadBytes !== saved.max_download_bytes ||
    (["enabled", "reuse_backup_s3", "bucket", "prefix", "public_base_url", "presign_expiry_hours", "endpoint", "region", "access_key_id", "force_path_style"] as const)
      .some(k => values[k] !== saved[k]);

  const payload = () => ({
    enabled: values.enabled,
    reuse_backup_s3: values.reuse_backup_s3,
    bucket: values.bucket.trim(),
    prefix: values.prefix.trim(),
    public_base_url: values.public_base_url.trim(),
    presign_expiry_hours: Math.max(0, Number(values.presign_expiry_hours) || 0),
    max_download_bytes: maxDownloadBytes,
    endpoint: values.endpoint.trim(),
    region: values.region.trim(),
    access_key_id: values.access_key_id.trim(),
    force_path_style: values.force_path_style,
    ...(values.secret_access_key ? {secret_access_key: values.secret_access_key} : {}),
  });

  const save = (totp?: string) =>
    action.run(async () => {
      const updated = await api(scopedPath, configSchema, "PUT", {...payload(), ...(totp ? {totp} : {})});
      if (values.secret_access_key) setHasSecret(true);
      setSaved(updated);
      setValues(toValues(updated));
      setConfirming(false);
      toast("生图对象存储配置已保存");
    });

  const own = !values.reuse_backup_s3;

  return (
    <Form
      id={formID}
      busy={action.busy}
      errors={action.fieldErrors}
      onSubmit={() => {
        if (stepUp) { action.clearError(); setConfirming(true); } else void save();
      }}
    >
      <InsetGroup
        title="生图对象存储"
        actions={
          <Button
            type="button"
            size="sm"
            variant="outline"
            busy={action.busy}
            onClick={() =>
              void action.run(async () => {
                const result = await api(withSiteKey(path + "/test", siteKey), testSchema, "POST", payload());
                if (!result.ok) throw new Error(result.message || "无法访问对象存储，请核对配置。");
                toast("生图对象存储连接测试通过");
              })
            }
          >
            测试连接
          </Button>
        }
      >
        <InsetRow label="启用生图对象存储"><Switch hideLabel label="启用生图对象存储" checked={values.enabled} onChange={enabled => set({enabled})} /></InsetRow>
        <InsetRow label="复用备份对象存储"><Switch hideLabel label="复用备份存储" checked={values.reuse_backup_s3} onChange={reuse_backup_s3 => set({reuse_backup_s3})} /></InsetRow>
        {own && (
          <InsetRow label="使用路径式寻址（Path-Style）">
            <Switch hideLabel label="使用路径式寻址" checked={values.force_path_style} onChange={force_path_style => set({force_path_style})} />
          </InsetRow>
        )}
      </InsetGroup>

      <FormGrid>
        {textFields.filter(([name]) => own || name === "prefix" || name === "public_base_url").map(([name, label]) => (
          <Field key={name} label={label} name={name}>
            <Input name={name} value={values[name]} onChange={e => set({[name]: e.currentTarget.value})} />
          </Field>
        ))}
        {own && (
          <Field label="访问密钥 Secret" name="secret_access_key">
            <PasswordInput
              name="secret_access_key"
              toggleLabel="访问密钥"
              autoComplete="new-password"
              placeholder={hasSecret ? "已配置，留空保持不变" : "输入访问密钥"}
              value={values.secret_access_key}
              onChange={e => set({secret_access_key: e.currentTarget.value})}
            />
          </Field>
        )}
        <Field label="预签名链接有效期" name="presign_expiry_hours">
          <Input name="presign_expiry_hours" type="number" min={0} suffix="小时" placeholder="0 为默认" value={String(values.presign_expiry_hours)} onChange={e => set({presign_expiry_hours: Number(e.currentTarget.value)})} />
        </Field>
        <Field label="单次下载上限" name="max_download_bytes" hint={maxDownloadBytes > 0 ? `合 ${formatBytes(maxDownloadBytes)}` : "0 表示使用官方默认值"}>
          <Input
            name="max_download_bytes"
            type="number"
            min={0}
            step="any"
            suffix="MB"
            value={values.max_download_mb}
            onChange={e => set({max_download_mb: e.currentTarget.value})}
          />
        </Field>
      </FormGrid>

      <SaveBar
        dirty={dirty}
        busy={action.busy}
        error={!confirming ? action.error : ""}
        submitLabel="保存生图存储"
        onReset={() => { setValues(toValues(saved)); action.clearError(); }}
      />

      {confirming && (
        <StepUpDialog
          title="保存生图对象存储配置"
          actionLabel="保存"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => setConfirming(false)}
          onConfirm={({totp}) => void save(totp)}
        />
      )}
    </Form>
  );
}
