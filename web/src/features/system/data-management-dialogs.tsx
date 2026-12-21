import {useId, useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import {
  dmConfigSchema,
  dmCreateJobSchema,
  dmS3ProfileSchema,
  dmSourceProfileSchema,
  dmTestS3Schema,
} from "@/schemas";
import {
  Button,
  Checkbox,
  Field,
  Form,
  FormGrid,
  InlineStack,
  Input,
  InsetGroup,
  PasswordInput,
  SaveBar,
  Select,
  StepUpDialog,
  Switch,
  toast,
  useSiteKey,
  withSiteKey,
} from "@/ui";

export const dmBase = "/admin/data-management";

export type DMConfig = z.infer<typeof dmConfigSchema>;
export type SourceProfile = z.infer<typeof dmSourceProfileSchema>;
export type S3Profile = z.infer<typeof dmS3ProfileSchema>;
export type SourceType = "postgres" | "redis";

export function DMConfigForm({
  initial,
  canWrite,
  stepUp,
  onSaved,
}: {
  initial: DMConfig;
  canWrite: boolean;
  stepUp: boolean;
  onSaved: () => void;
}) {
  const siteKey = useSiteKey();
  const formID = useId();
  const [saved, setSaved] = useState(initial);
  const [sourceMode, setSourceMode] = useState(initial.source_mode || "direct");
  const [retentionDays, setRetentionDays] = useState(String(initial.retention_days));
  const [keepLast, setKeepLast] = useState(String(initial.keep_last));
  const [confirming, setConfirming] = useState(false);
  const action = useAction();

  const dirty =
    sourceMode !== (saved.source_mode || "direct") ||
    retentionDays.trim() !== String(saved.retention_days) ||
    keepLast.trim() !== String(saved.keep_last);

  const save = (totp?: string) =>
    action.run(async () => {
      const updated = await api(withSiteKey(`${dmBase}/config`, siteKey), dmConfigSchema, "PUT", {
        source_mode: sourceMode,
        retention_days: Number(retentionDays),
        keep_last: Number(keepLast),
        active_postgres_profile_id: saved.active_postgres_profile_id,
        active_redis_profile_id: saved.active_redis_profile_id,
        active_s3_profile_id: saved.active_s3_profile_id,
        postgres: {
          host: saved.postgres.host,
          port: saved.postgres.port,
          user: saved.postgres.user,
          database: saved.postgres.database,
          ssl_mode: saved.postgres.ssl_mode,
          container_name: saved.postgres.container_name,
        },
        redis: {
          addr: saved.redis.addr,
          username: saved.redis.username,
          db: saved.redis.db,
          container_name: saved.redis.container_name,
        },
        s3: {
          enabled: saved.s3.enabled,
          endpoint: saved.s3.endpoint,
          region: saved.s3.region,
          bucket: saved.s3.bucket,
          access_key_id: saved.s3.access_key_id,
          prefix: saved.s3.prefix,
          force_path_style: saved.s3.force_path_style,
          use_ssl: saved.s3.use_ssl,
        },
        ...(totp ? {totp} : {}),
      });
      setSaved(updated);
      setSourceMode(updated.source_mode || "direct");
      setRetentionDays(String(updated.retention_days));
      setKeepLast(String(updated.keep_last));
      setConfirming(false);
      toast("代理配置已保存");
      onSaved();
    });

  return (
    <Form
      id={formID}
      busy={action.busy}
      errors={action.fieldErrors}
      onSubmit={() => {
        if (!canWrite) return;
        if (stepUp) {
          action.clearError();
          setConfirming(true);
        } else {
          void save();
        }
      }}
    >
      <InsetGroup title="代理策略配置">
        <FormGrid>
          <Field label="采集模式" name="source_mode">
            <Select
              name="source_mode"
              disabled={!canWrite}
              value={sourceMode}
              onChange={e => setSourceMode(e.currentTarget.value)}
            >
              <option value="direct">直连（direct）</option>
              <option value="docker_exec">容器执行（docker_exec）</option>
            </Select>
          </Field>
          <Field label="保留天数" name="retention_days">
            <Input
              name="retention_days"
              type="number"
              min={0}
              max={36500}
              suffix="天"
              disabled={!canWrite}
              value={retentionDays}
              onChange={e => setRetentionDays(e.currentTarget.value)}
              required
            />
          </Field>
          <Field label="保留份数" name="keep_last">
            <Input
              name="keep_last"
              type="number"
              min={0}
              max={10000}
              suffix="份"
              disabled={!canWrite}
              value={keepLast}
              onChange={e => setKeepLast(e.currentTarget.value)}
              required
            />
          </Field>
        </FormGrid>
      </InsetGroup>

      {canWrite && (
        <SaveBar
          dirty={dirty}
          busy={action.busy}
          error={!confirming ? action.error : ""}
          submitLabel="保存代理配置"
          onReset={() => {
            setSourceMode(saved.source_mode || "direct");
            setRetentionDays(String(saved.retention_days));
            setKeepLast(String(saved.keep_last));
            action.clearError();
          }}
        />
      )}

      {confirming && (
        <StepUpDialog
          title="保存代理配置"
          confirmLabel="确认保存"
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

export function CreateJobDialog({
  pgItems,
  redisItems,
  s3Items,
  onClose,
  onCreated,
}: {
  pgItems: SourceProfile[];
  redisItems: SourceProfile[];
  s3Items: S3Profile[];
  onClose: () => void;
  onCreated: () => void;
}) {
  const siteKey = useSiteKey();
  const [backupType, setBackupType] = useState<"postgres" | "redis" | "full">("full");
  const [uploadToS3, setUploadToS3] = useState(true);
  const [pgID, setPgID] = useState(() => pgItems.find(i => i.is_active)?.profile_id ?? "");
  const [redisID, setRedisID] = useState(() => redisItems.find(i => i.is_active)?.profile_id ?? "");
  const [s3ID, setS3ID] = useState(() => s3Items.find(i => i.is_active)?.profile_id ?? "");
  const [operationID] = useState(() => `dm-${crypto.randomUUID()}`);
  const action = useAction();

  return (
    <StepUpDialog
      title="创建增强备份作业"
      confirmLabel="提交作业"
      busy={action.busy}
      error={action.error}
      fieldErrors={action.fieldErrors}
      onClose={onClose}
      onConfirm={({totp}) =>
        void action.run(async () => {
          await api(withSiteKey(`${dmBase}/backups`, siteKey), dmCreateJobSchema, "POST", {
            backup_type: backupType,
            upload_to_s3: uploadToS3,
            ...(pgID ? {postgres_profile_id: pgID} : {}),
            ...(redisID ? {redis_profile_id: redisID} : {}),
            ...(uploadToS3 && s3ID ? {s3_profile_id: s3ID} : {}),
            operation_id: operationID,
            ...(totp ? {totp} : {}),
          });
          onCreated();
        })
      }
    >
      <FormGrid>
        <Field label="备份类型" name="backup_type">
          <Select
            name="backup_type"
            value={backupType}
            onChange={e => setBackupType(e.currentTarget.value as "postgres" | "redis" | "full")}
          >
            <option value="full">全量（PostgreSQL + Redis）</option>
            <option value="postgres">仅 PostgreSQL</option>
            <option value="redis">仅 Redis</option>
          </Select>
        </Field>
        {backupType !== "redis" && pgItems.length > 0 && (
          <Field label="PostgreSQL 配置档" name="postgres_profile_id">
            <Select name="postgres_profile_id" value={pgID} onChange={e => setPgID(e.currentTarget.value)}>
              <option value="">默认启用</option>
              {pgItems.map(item => (
                <option key={item.profile_id} value={item.profile_id}>{item.name || item.profile_id}</option>
              ))}
            </Select>
          </Field>
        )}
        {backupType !== "postgres" && redisItems.length > 0 && (
          <Field label="Redis 配置档" name="redis_profile_id">
            <Select name="redis_profile_id" value={redisID} onChange={e => setRedisID(e.currentTarget.value)}>
              <option value="">默认启用</option>
              {redisItems.map(item => (
                <option key={item.profile_id} value={item.profile_id}>{item.name || item.profile_id}</option>
              ))}
            </Select>
          </Field>
        )}
        {uploadToS3 && s3Items.length > 0 && (
          <Field label="S3 配置档" name="s3_profile_id">
            <Select name="s3_profile_id" value={s3ID} onChange={e => setS3ID(e.currentTarget.value)}>
              <option value="">默认启用</option>
              {s3Items.map(item => (
                <option key={item.profile_id} value={item.profile_id}>{item.name || item.profile_id}</option>
              ))}
            </Select>
          </Field>
        )}
      </FormGrid>
      <Checkbox label="同时上传至 S3" checked={uploadToS3} onChange={setUploadToS3}>
        同时上传至 S3
      </Checkbox>
    </StepUpDialog>
  );
}

export function SourceProfileDialog({
  sourceType,
  existing,
  onClose,
  onSaved,
}: {
  sourceType: SourceType;
  existing?: SourceProfile;
  onClose: () => void;
  onSaved: () => void;
}) {
  const siteKey = useSiteKey();
  const [profileID, setProfileID] = useState(existing?.profile_id ?? "");
  const [name, setName] = useState(existing?.name ?? "");
  const [host, setHost] = useState(existing?.config.host ?? "127.0.0.1");
  const [port, setPort] = useState(String(existing?.config.port || 5432));
  const [user, setUser] = useState(existing?.config.user ?? "postgres");
  const [database, setDatabase] = useState(existing?.config.database ?? "sub2api");
  const [sslMode, setSslMode] = useState(existing?.config.ssl_mode ?? "disable");
  const [addr, setAddr] = useState(existing?.config.addr ?? "127.0.0.1:6379");
  const [username, setUsername] = useState(existing?.config.username ?? "");
  const [db, setDB] = useState(String(existing?.config.db ?? 0));
  const [containerName, setContainerName] = useState(existing?.config.container_name ?? "");
  const [password, setPassword] = useState("");
  const [setActive, setSetActive] = useState(false);
  const action = useAction();

  return (
    <StepUpDialog
      title={existing ? `编辑 ${sourceType} 配置档` : `新增 ${sourceType} 配置档`}
      confirmLabel="保存"
      busy={action.busy}
      error={action.error}
      fieldErrors={action.fieldErrors}
      onClose={onClose}
      onConfirm={({totp}) =>
        void action.run(async () => {
          const config =
            sourceType === "postgres"
              ? {
                  host: host.trim(),
                  port: Number(port) || 5432,
                  user: user.trim(),
                  database: database.trim(),
                  ssl_mode: sslMode.trim(),
                  container_name: containerName.trim(),
                  ...(password ? {password} : {}),
                }
              : {
                  addr: addr.trim(),
                  username: username.trim(),
                  db: Number(db) || 0,
                  container_name: containerName.trim(),
                  ...(password ? {password} : {}),
                };
          if (existing) {
            await api(
              withSiteKey(`${dmBase}/sources/${sourceType}/profiles/${existing.profile_id}`, siteKey),
              dmSourceProfileSchema,
              "PUT",
              {name: name.trim(), config, ...(totp ? {totp} : {})},
            );
          } else {
            await api(
              withSiteKey(`${dmBase}/sources/${sourceType}/profiles`, siteKey),
              dmSourceProfileSchema,
              "POST",
              {profile_id: profileID.trim(), name: name.trim(), config, set_active: setActive, ...(totp ? {totp} : {})},
            );
          }
          onSaved();
        })
      }
    >
      <FormGrid>
        {!existing && (
          <Field label="配置档标识" name="profile_id">
            <Input name="profile_id" value={profileID} onChange={e => setProfileID(e.currentTarget.value)} required />
          </Field>
        )}
        <Field label="显示名称" name="name">
          <Input name="name" value={name} onChange={e => setName(e.currentTarget.value)} required />
        </Field>
        {sourceType === "postgres" ? (
          <>
            <Field label="主机" name="host">
              <Input name="host" value={host} onChange={e => setHost(e.currentTarget.value)} />
            </Field>
            <Field label="端口" name="port">
              <Input name="port" type="number" min={1} max={65535} value={port} onChange={e => setPort(e.currentTarget.value)} />
            </Field>
            <Field label="用户名" name="user">
              <Input name="user" value={user} onChange={e => setUser(e.currentTarget.value)} />
            </Field>
            <Field label="数据库" name="database">
              <Input name="database" value={database} onChange={e => setDatabase(e.currentTarget.value)} />
            </Field>
            <Field label="SSL 模式" name="ssl_mode">
              <Input name="ssl_mode" value={sslMode} onChange={e => setSslMode(e.currentTarget.value)} />
            </Field>
          </>
        ) : (
          <>
            <Field label="地址" name="addr">
              <Input name="addr" value={addr} onChange={e => setAddr(e.currentTarget.value)} />
            </Field>
            <Field label="用户名" name="username">
              <Input name="username" value={username} onChange={e => setUsername(e.currentTarget.value)} />
            </Field>
            <Field label="数据库编号" name="db">
              <Input name="db" type="number" min={0} max={15} value={db} onChange={e => setDB(e.currentTarget.value)} />
            </Field>
          </>
        )}
        <Field label="容器名称" name="container_name">
          <Input name="container_name" value={containerName} onChange={e => setContainerName(e.currentTarget.value)} />
        </Field>
        <Field label="密码" name="password">
          <PasswordInput
            name="password"
            toggleLabel="密码"
            autoComplete="new-password"
            placeholder={existing ? "留空保持不变" : ""}
            value={password}
            onChange={e => setPassword(e.currentTarget.value)}
          />
        </Field>
      </FormGrid>
      {!existing && (
        <Checkbox label="创建后立即启用" checked={setActive} onChange={setSetActive}>
          创建后立即启用
        </Checkbox>
      )}
    </StepUpDialog>
  );
}

export function S3ProfileDialog({
  existing,
  onClose,
  onSaved,
}: {
  existing?: S3Profile;
  onClose: () => void;
  onSaved: () => void;
}) {
  const siteKey = useSiteKey();
  const [profileID, setProfileID] = useState(existing?.profile_id ?? "");
  const [name, setName] = useState(existing?.name ?? "");
  const [enabled, setEnabled] = useState(existing?.s3.enabled ?? true);
  const [endpoint, setEndpoint] = useState(existing?.s3.endpoint ?? "");
  const [region, setRegion] = useState(existing?.s3.region ?? "us-east-1");
  const [bucket, setBucket] = useState(existing?.s3.bucket ?? "");
  const [accessKeyID, setAccessKeyID] = useState(existing?.s3.access_key_id ?? "");
  const [secretAccessKey, setSecretAccessKey] = useState("");
  const [prefix, setPrefix] = useState(existing?.s3.prefix ?? "");
  const [forcePathStyle, setForcePathStyle] = useState(existing?.s3.force_path_style ?? true);
  const [useSSL, setUseSSL] = useState(existing?.s3.use_ssl ?? true);
  const [setActive, setSetActive] = useState(false);
  const action = useAction();

  return (
    <StepUpDialog
      title={existing ? "编辑 S3 配置档" : "新增 S3 配置档"}
      confirmLabel="保存"
      busy={action.busy}
      error={action.error}
      fieldErrors={action.fieldErrors}
      onClose={onClose}
      onConfirm={({totp}) =>
        void action.run(async () => {
          const baseBody = {
            name: name.trim(),
            enabled,
            endpoint: endpoint.trim(),
            region: region.trim(),
            bucket: bucket.trim(),
            access_key_id: accessKeyID.trim(),
            prefix: prefix.trim(),
            force_path_style: forcePathStyle,
            use_ssl: useSSL,
            ...(secretAccessKey ? {secret_access_key: secretAccessKey} : {}),
            ...(totp ? {totp} : {}),
          };
          if (existing) {
            await api(
              withSiteKey(`${dmBase}/s3/profiles/${existing.profile_id}`, siteKey),
              dmS3ProfileSchema,
              "PUT",
              baseBody,
            );
          } else {
            await api(
              withSiteKey(`${dmBase}/s3/profiles`, siteKey),
              dmS3ProfileSchema,
              "POST",
              {...baseBody, profile_id: profileID.trim(), set_active: setActive},
            );
          }
          onSaved();
        })
      }
    >
      <FormGrid>
        {!existing && (
          <Field label="配置档标识" name="profile_id">
            <Input name="profile_id" value={profileID} onChange={e => setProfileID(e.currentTarget.value)} required />
          </Field>
        )}
        <Field label="显示名称" name="name">
          <Input name="name" value={name} onChange={e => setName(e.currentTarget.value)} required />
        </Field>
        <Field label="端点地址" name="endpoint">
          <Input name="endpoint" value={endpoint} onChange={e => setEndpoint(e.currentTarget.value)} />
        </Field>
        <Field label="存储区域" name="region">
          <Input name="region" value={region} onChange={e => setRegion(e.currentTarget.value)} required />
        </Field>
        <Field label="存储桶" name="bucket">
          <Input name="bucket" value={bucket} onChange={e => setBucket(e.currentTarget.value)} required />
        </Field>
        <Field label="访问密钥 ID" name="access_key_id">
          <Input name="access_key_id" value={accessKeyID} onChange={e => setAccessKeyID(e.currentTarget.value)} />
        </Field>
        <Field label="对象前缀" name="prefix">
          <Input name="prefix" value={prefix} onChange={e => setPrefix(e.currentTarget.value)} />
        </Field>
        <Field label="访问密钥 Secret" name="secret_access_key">
          <PasswordInput
            name="secret_access_key"
            toggleLabel="访问密钥"
            autoComplete="new-password"
            placeholder={existing ? "留空保持不变" : ""}
            value={secretAccessKey}
            onChange={e => setSecretAccessKey(e.currentTarget.value)}
          />
        </Field>
      </FormGrid>
      <InlineStack wrap>
        <Switch label="启用" checked={enabled} onChange={setEnabled} />
        <Switch label="路径式寻址" checked={forcePathStyle} onChange={setForcePathStyle} />
        <Switch label="使用 SSL" checked={useSSL} onChange={setUseSSL} />
        {!existing && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            busy={action.busy}
            onClick={() =>
              void action.run(async () => {
                const res = await api(withSiteKey(`${dmBase}/s3/test`, siteKey), dmTestS3Schema, "POST", {
                  endpoint: endpoint.trim(),
                  region: region.trim(),
                  bucket: bucket.trim(),
                  access_key_id: accessKeyID.trim(),
                  secret_access_key: secretAccessKey,
                  prefix: prefix.trim(),
                  force_path_style: forcePathStyle,
                  use_ssl: useSSL,
                });
                if (!res.ok) throw new Error(res.message || "S3 连接测试未通过");
                toast("S3 连接测试通过");
              })
            }
          >
            测试连接
          </Button>
        )}
      </InlineStack>
      {!existing && (
        <Checkbox label="创建后立即启用" checked={setActive} onChange={setSetActive}>
          创建后立即启用
        </Checkbox>
      )}
    </StepUpDialog>
  );
}
