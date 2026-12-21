import {useMemo} from "react";
import {Badge, Input, InsetGroup, InsetRow, PasswordInput, Select, Switch, Textarea} from "@/ui";

export const PLUGIN_SECRET_MASK = "••••••••";

type SchemaProp = {
  type?: string;
  title?: string;
  description?: string;
  format?: string;
  enum?: string[];
  "x-sensitive"?: boolean;
  sensitive?: boolean;
  secret?: boolean;
  writeOnly?: boolean;
};

function isSchemaSensitive(prop?: SchemaProp): boolean {
  if (!prop) return false;
  if (prop.format?.toLowerCase() === "password") return true;
  return Boolean(prop["x-sensitive"] || prop.sensitive || prop.secret || prop.writeOnly);
}

function asSchemaProps(config: Record<string, unknown>): Record<string, SchemaProp> {
  const schema = (config.config_schema ?? config.schema) as {properties?: Record<string, SchemaProp>} | undefined;
  if (schema && typeof schema === "object" && schema.properties && typeof schema.properties === "object") {
    return schema.properties;
  }
  return {};
}

export function PluginConfigForm({
  config,
  sensitiveFields,
  configuredFields,
  draft,
  onChange,
  disabled,
}: {
  config: Record<string, unknown>;
  sensitiveFields: readonly string[];
  configuredFields: readonly string[];
  draft: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  disabled?: boolean;
}) {
  const schemaProps = useMemo(() => asSchemaProps(config), [config]);
  const sensitiveSet = useMemo(() => new Set(sensitiveFields), [sensitiveFields]);
  const configuredSet = useMemo(() => new Set(configuredFields), [configuredFields]);

  const keys = useMemo(() => {
    const merged = new Set<string>([...Object.keys(schemaProps), ...Object.keys(config)]);
    merged.delete("config_schema");
    merged.delete("schema");
    return [...merged];
  }, [config, schemaProps]);

  if (keys.length === 0) {
    return <div className="muted text-fine">该插件当前没有可编辑的配置项。</div>;
  }

  return (
    <InsetGroup title="插件配置">
      {keys.map(key => {
        const prop = schemaProps[key];
        const label = prop?.title || key;
        const val = draft[key];
        const isSensitive = sensitiveSet.has(key) || isSchemaSensitive(prop);
        const isConfigured = configuredSet.has(key);

        if (isSensitive) {
          const rawStr = typeof val === "string" ? val : "";
          const keepingMask = rawStr === PLUGIN_SECRET_MASK;
          return (
            <InsetRow
              key={key}
              vertical
              label={
                <span className="inline-flex items-center gap-2">
                  <span>{label}</span>
                  {isConfigured && <Badge variant="soft" tone="info">已配置</Badge>}
                </span>
              }
            >
              <PasswordInput
                aria-label={label}
                toggleLabel={label}
                autoComplete="new-password"
                disabled={disabled}
                placeholder={isConfigured ? "已配置（留空保持原值）" : "未配置"}
                value={keepingMask ? "" : rawStr}
                onChange={e => onChange({...draft, [key]: e.target.value})}
              />
            </InsetRow>
          );
        }

        if (prop?.type === "boolean" || typeof val === "boolean") {
          return (
            <InsetRow key={key} label={label}>
              <Switch
                hideLabel
                label={label}
                checked={Boolean(val)}
                disabled={disabled}
                onChange={next => onChange({...draft, [key]: next})}
              />
            </InsetRow>
          );
        }

        if (prop?.enum && prop.enum.length > 0) {
          return (
            <InsetRow key={key} vertical label={label}>
              <Select
                aria-label={label}
                disabled={disabled}
                value={String(val ?? "")}
                onChange={e => onChange({...draft, [key]: e.target.value})}
              >
                {prop.enum.map(opt => (
                  <option key={opt} value={opt}>{opt}</option>
                ))}
              </Select>
            </InsetRow>
          );
        }

        if (prop?.type === "integer" || prop?.type === "number" || typeof val === "number") {
          return (
            <InsetRow key={key} vertical label={label}>
              <Input
                aria-label={label}
                type="number"
                disabled={disabled}
                value={val === undefined || val === null ? "" : String(val)}
                onChange={e => onChange({...draft, [key]: e.target.value === "" ? "" : Number(e.target.value)})}
              />
            </InsetRow>
          );
        }

        if (val !== null && typeof val === "object") {
          const textValue = typeof val === "string" ? val : JSON.stringify(val, null, 2);
          return (
            <InsetRow key={key} vertical label={label}>
              <Textarea
                aria-label={label}
                rows={4}
                disabled={disabled}
                value={textValue}
                onChange={e => {
                  try {
                    const parsed: unknown = JSON.parse(e.target.value);
                    onChange({...draft, [key]: parsed});
                  } catch {
                    onChange({...draft, [key]: e.target.value});
                  }
                }}
              />
            </InsetRow>
          );
        }

        return (
          <InsetRow key={key} vertical label={label}>
            <Input
              aria-label={label}
              type="text"
              disabled={disabled}
              value={val === undefined || val === null ? "" : String(val)}
              onChange={e => onChange({...draft, [key]: e.target.value})}
            />
          </InsetRow>
        );
      })}
    </InsetGroup>
  );
}
