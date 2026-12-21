import type {CSSProperties, ReactNode} from "react";
import {Cpu, Hash, KeyRound, Layers3, Network, Server, UserRound, Workflow} from "lucide-react";
import {cn} from "cn";
import {entityHref, type EntityKind} from "@/lib/navigation";
import {entityLabel} from "@/lib/format";
import {platformIconURL, platformName, platformShort, platformToneStyle} from "@/lib/platforms";
import {Badge} from "../primitives/badge";
import {CopyButton} from "../patterns/copy-button";
import {Tooltip} from "../primitives/tooltip";
import typesafeLogo from "../platform-logos/typesafe.png";

const platformLogos = import.meta.glob<string>("../platform-logos/*.svg", {query: "?url", import: "default", eager: true});

export function platformLabel(platform: string) {
  return platformName(platform);
}

/** 唯一底层平台图标原语：优先 TOML icon_url → 内置官方 SVG 蒙版 → 复合路由图标 → 首字母兜底。 */
export function PlatformMark({
  platform,
  colored = false,
  className,
}: {
  platform: string;
  colored?: boolean;
  className?: string;
}) {
  const customIcon = platformIconURL(platform);
  const toneStyle = colored ? platformToneStyle(platform) : undefined;
  if (customIcon) {
    return <img src={customIcon} className={cn("platform-mark", className)} alt="" />;
  }
  if (platform === "typesafe") {
    return <img src={typesafeLogo} className={cn("platform-mark", className)} alt="" />;
  }
  if (platform === "composite") {
    return <Workflow className={cn("platform-mark", colored && "platform-mark-colored", className)} style={toneStyle} aria-hidden />;
  }
  const logo = platformLogos[`../platform-logos/${platform}.svg`];
  if (logo) {
    return (
      <span
        aria-hidden
        className={cn("platform-logo", colored && "platform-mark-colored", className)}
        style={{...toneStyle, "--platform-logo": `url("${logo}")`} as CSSProperties}
      />
    );
  }
  return (
    <span aria-hidden className={cn("platform-fallback-letter", colored && "platform-mark-colored", className)} style={toneStyle}>
      {platformShort(platform)}
    </span>
  );
}

export function PlatformDot({platform, className}: {platform: string; className?: string}) {
  return <PlatformMark platform={platform} colored className={cn("acct-plat-mark", className)} />;
}

export function PlatformMonogram({platform, className}: {platform: string; className?: string}) {
  return (
    <span className={cn("acct-monogram", className)} style={platformToneStyle(platform)} aria-hidden>
      <PlatformMark platform={platform} />
    </span>
  );
}

const accountTypes: Record<string, string> = {
  oauth: "OAuth", apikey: "API Key", "setup-token": "Setup Token", upstream: "上游转发",
  bedrock: "Bedrock", service_account: "服务账号",
};

export function PlatformBadge({platform, type}: {platform: string; type?: string}) {
  if (!platform) return <span className="muted">—</span>;
  const tone = platform === "composite" ? "info" : "neutral";
  return (
    <Badge variant="soft" tone={tone} className="swift-platform-badge">
      <PlatformMark platform={platform} colored />
      {platformLabel(platform)}
      {type && <span className="muted"> · {Object.hasOwn(accountTypes, type) ? accountTypes[type] : type}</span>}
    </Badge>
  );
}

const entityIcons: Record<EntityKind, typeof UserRound> = {
  user: UserRound,
  group: Layers3,
  account: Server,
  proxy: Network,
  key: KeyRound,
  model: Cpu,
  request: Hash,
};

export function EntityLink({
  kind,
  id,
  label,
  meta,
  extra,
  onClick,
  className,
}: {
  kind: EntityKind;
  id: string | number;
  label?: ReactNode;
  meta?: ReactNode;
  extra?: Record<string, string | number | undefined>;
  onClick?: () => void;
  className?: string;
}) {
  const Icon = entityIcons[kind];
  const display = label === undefined || label === null || (typeof label === "string" && !label.trim())
    ? entityLabel()
    : label;
  const href = entityHref(kind, id, extra);

  const tip = typeof display === "string" && display.length > 14 ? display : undefined;

  if (onClick) {
    const el = (
      <button
        type="button"
        onClick={event => {
          event.stopPropagation();
          onClick();
        }}
        className={cn("swift-entity weir-press-fill", className)}
      >
        <Icon aria-hidden />
        <span className="swift-entity-label">{display}</span>
        {meta !== undefined && <span className="swift-entity-meta">{meta}</span>}
      </button>
    );
    return tip ? <Tooltip content={tip} side="top">{el}</Tooltip> : el;
  }

  const link = (
    <a
      href={href}
      onClick={event => event.stopPropagation()}
      className={cn("swift-entity weir-press-fill", className)}
    >
      <Icon aria-hidden />
      <span className="swift-entity-label">{display}</span>
      {meta !== undefined && <span className="swift-entity-meta">{meta}</span>}
    </a>
  );
  return tip ? <Tooltip content={tip} side="top">{link}</Tooltip> : link;
}

export function TraceId({value, linkToOps = false}: {value: string; linkToOps?: boolean}) {
  if (!value) return <span className="muted">—</span>;
  const short = value.length > 12 ? `${value.slice(0, 8)}…` : value;
  const codeNode = linkToOps ? (
    <a href={entityHref("request", value)} onClick={e => e.stopPropagation()} className="code-mono">
      {short}
    </a>
  ) : (
    <code className="code-mono">{short}</code>
  );
  return (
    <span className="swift-trace">
      {value.length > 12 ? <Tooltip content={value} side="top">{codeNode}</Tooltip> : codeNode}
      <CopyButton value={value} label="复制请求编号" size="icon-xs" />
    </span>
  );
}
