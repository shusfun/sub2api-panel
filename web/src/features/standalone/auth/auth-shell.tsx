import type {ReactNode} from "react";
import type {StandaloneAgreementDoc, StandaloneConfig} from "@/schemas";
import {navigatePath} from "@/app/route";
import {Brand, Button, InlineStack, InsetGroup, InsetRow, Overlay, Stack, ThemeControl} from "@/ui";
import {isSafeHttpUrl, sanitizeLinkHref} from "./logic";

export function safeLogoUrl(raw: string | null | undefined): string | undefined {
  if (!raw) return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (trimmed.startsWith("/") && !trimmed.startsWith("//") && !trimmed.startsWith("/\\")) {
    return trimmed;
  }
  return isSafeHttpUrl(trimmed) ? trimmed : undefined;
}

export function StandaloneAuthShell({
  config,
  title,
  subtitle,
  showHomeLink = true,
  footer,
  children,
}: {
  config: StandaloneConfig;
  title: ReactNode;
  subtitle?: ReactNode;
  showHomeLink?: boolean;
  footer?: ReactNode;
  children: ReactNode;
}) {
  const siteName = config.site_name || "Sub2API";
  const logo = safeLogoUrl(config.site_logo);
  const docUrl = sanitizeLinkHref(config.doc_url);
  const showHome = showHomeLink && !config.backend_mode_enabled;

  return (
    <div className="auth-shell">
      <header className="auth-topbar">
        {showHome ? (
          <a
            href="/home"
            className="auth-brand-link"
            onClick={event => {
              event.preventDefault();
              navigatePath("/home");
            }}
          >
            <Brand name={siteName} logo={logo} />
          </a>
        ) : (
          <div className="auth-brand-link">
            <Brand name={siteName} logo={logo} />
          </div>
        )}
        <InlineStack density="compact">
          {showHome && (
            <Button variant="ghost" size="sm" onClick={() => navigatePath("/home")}>
              返回首页
            </Button>
          )}
          <ThemeControl />
        </InlineStack>
      </header>

      <main className="auth-stage">
        <section className="auth-card">
          <div className="auth-form-head">
            <div className="auth-form-titles">
              <h1>{title}</h1>
              {subtitle && <p>{subtitle}</p>}
            </div>
          </div>
          <div className="auth-form-body">{children}</div>
          {footer}
        </section>
      </main>

      <footer className="auth-footer-meta">
        <span>© {new Date().getFullYear()} {siteName}</span>
        {config.site_subtitle && <span>{config.site_subtitle}</span>}
        {config.contact_info && <span>联系：{config.contact_info}</span>}
        {docUrl && (
          <a href={docUrl} target="_blank" rel="noopener noreferrer">
            文档
          </a>
        )}
      </footer>
    </div>
  );
}

export function AgreementOverlay({
  open,
  docs,
  onClose,
  onAccept,
}: {
  open: boolean;
  docs: readonly StandaloneAgreementDoc[];
  onClose: () => void;
  onAccept: () => void;
}) {
  return (
    <Overlay
      open={open}
      onClose={onClose}
      title="站点服务协议"
      footer={
        <InlineStack>
          <Button variant="outline" onClick={onClose}>
            关闭
          </Button>
          <Button onClick={onAccept}>同意并继续</Button>
        </InlineStack>
      }
    >
      <Stack>
        {docs.map(doc => (
          <InsetGroup inset key={doc.id} title={doc.title}>
            <InsetRow label="正文">
              <div className="notice-reader-body">{doc.content_md}</div>
            </InsetRow>
          </InsetGroup>
        ))}
      </Stack>
    </Overlay>
  );
}
