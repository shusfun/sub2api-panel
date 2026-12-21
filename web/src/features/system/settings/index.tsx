import {useCallback, useMemo, useState} from "react";
import {
  Bell, ChevronLeft, CreditCard, FileText, Globe, HardDrive, Key, KeyRound, Laptop, Lock, Mail,
  Scale, Settings, Share2, ShieldCheck, Sliders, Sparkles, UserCheck, UserPlus, UserRound,
} from "lucide-react";
import {api} from "@/lib/http";
import {adminSettingSectionsSchema} from "@/schemas";
import {useResource} from "@/lib/requests";
import {navigateTo} from "@/app/route";
import {Badge, Button, ConfirmDialog, InlineStack, SearchInput, Segmented, SiteScopeEmptyState, StatusDot, singleSiteKey, type SiteScope} from "@/ui";
import {PersonalSection, personalSections} from "./personal";
import {SettingSection} from "./section";
import {SectionTools} from "./tools";
import {LedgerSettingsSection, ledgerSettingsSection} from "./ledger";
import {BuiltinModulesSection, builtinModulesSection} from "./builtin-modules";
import {usePageAccess} from "@/app/page-access";
import {getNavigationMode} from "@/lib/navigation";

function sectionIcon(id: string) {
  const key = id.toLowerCase();
  if (key.includes("site") || key.includes("brand") || key.includes("general")) return Globe;
  if (key.includes("signup") || key.includes("register")) return UserPlus;
  if (key.includes("security") || key.includes("totp") || key.includes("risk")) return ShieldCheck;
  if (key.includes("oauth") || key.includes("sso")) return KeyRound;
  if (key.includes("access") || key.includes("key") || key.includes("passkey")) return Key;
  if (key.includes("mail") || key.includes("smtp")) return Mail;
  if (key.includes("pay") || key.includes("billing") || key.includes("order")) return CreditCard;
  if (key.includes("aff") || key.includes("invite") || key.includes("referral")) return Share2;
  if (key.includes("feature") || key.includes("module") || key.includes("switch")) return Sliders;
  if (key.includes("agree") || key.includes("terms") || key.includes("legal")) return FileText;
  if (key.includes("ledger") || key.includes("reconcile")) return Scale;
  if (key.includes("backup") || key.includes("storage") || key.includes("image")) return HardDrive;
  if (key.includes("notify") || key.includes("alert")) return Bell;
  if (key.includes("profile") || key.includes("account")) return UserRound;
  if (key.includes("session") || key.includes("device")) return Laptop;
  if (key.includes("password") || key.includes("auth")) return UserCheck;
  if (key.includes("update") || key.includes("panel")) return Sparkles;
  return Settings;
}

// 设置：左侧分区、右侧内容。
// scope=personal（/settings）只渲染个人分区；scope=site（/admin/settings）在选定单站后渲染后端下发的站点分区，再加上面板自有的“上游账本”。
export function SettingsWorkspace({
  scope,
  siteScope = {kind: "all"},
  canSiteSettings = false,
  stepUpEnabled,
  section,
  onSection,
}: {
  scope: "personal" | "site";
  siteScope?: SiteScope;
  canSiteSettings?: boolean;
  stepUpEnabled: boolean;
  section: string;
  onSection: (id: string) => void;
}) {
  const site = scope === "site";
  const isCenter = getNavigationMode() === "center";
  const builtinAccess = usePageAccess("plugins");
  const showBuiltinModules = site && isCenter && builtinAccess.canRead;
  const selectedSiteKey = site ? singleSiteKey(siteScope) : "";
  const needsSiteSelection = site && !selectedSiteKey;
  const catalog = useResource(() => api("/admin/settings", adminSettingSectionsSchema), "setting-sections", site && !needsSiteSelection);
  const siteSections = site
    ? [
        ...(needsSiteSelection ? [] : [...(catalog?.value?.items ?? []), ledgerSettingsSection]),
        ...(showBuiltinModules ? [builtinModulesSection] : []),
      ]
    : [];
  const sections = site ? siteSections : personalSections;
  const active = sections.find(item => item.id === section) ?? sections[0];
  const blockForSiteScope = needsSiteSelection && active?.id !== builtinModulesSection.id;
  const [navSearch, setNavSearch] = useState("");
  const [dirty, setDirty] = useState(false);
  const [sectionDraft, setSectionDraft] = useState<Record<string, unknown>>({});
  const [leaving, setLeaving] = useState<string>();
  const markDirty = useCallback((value: boolean) => setDirty(value), []);
  const go = (id: string) => dirty && id !== active?.id ? setLeaving(id) : onSection(id);
  const title = site ? "站点设置" : "账户设置";

  const filteredSections = useMemo(() => {
    const q = navSearch.trim().toLowerCase();
    if (!q) return sections;
    return sections.filter(item => {
      const hint = "hint" in item && typeof item.hint === "string" ? item.hint : "";
      return `${item.title} ${hint} ${item.id}`.toLowerCase().includes(q);
    });
  }, [navSearch, sections]);

  return (
    <div className="settings-layout" data-detail={section ? "" : undefined}>
      <nav className="settings-nav" aria-label={title}>
        {canSiteSettings && (
          <Segmented
            label="设置范围"
            value={scope}
            options={[["site", "站点设置"], ["personal", "账户设置"]] as const}
            onChange={next => {
              if (next === scope) return;
              if (dirty && site) {
                setLeaving("__personal__");
                return;
              }
              navigateTo(next === "site" ? "site-settings" : "settings");
            }}
          />
        )}
        {sections.length > 5 && (
          <SearchInput value={navSearch} onChange={setNavSearch} placeholder="快速筛选设置项…" ariaLabel="筛选设置分区" />
        )}
        <div className="settings-nav-list" role="list">
          {filteredSections.map(item => {
            const Icon = sectionIcon(item.id);
            const isActive = item.id === active?.id;
            const stepUp = stepUpEnabled && "step_up" in item && Boolean(item.step_up);
            return (
              <div
                key={item.id}
                role="button"
                tabIndex={0}
                aria-current={isActive ? "page" : undefined}
                className={`settings-nav-item${isActive ? " is-active" : ""}`}
                onClick={() => go(item.id)}
                onKeyDown={e => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); go(item.id); } }}
              >
                <span className="settings-nav-lead">
                  <Icon className="settings-nav-icon" aria-hidden />
                  <span>{item.title}</span>
                </span>
                <span className="settings-nav-end">
                  {isActive && dirty && <StatusDot tone="warn" />}
                  {stepUp && <Lock className="settings-nav-lock" aria-hidden />}
                </span>
              </div>
            );
          })}
          {site && !needsSiteSelection && !catalog?.value && (
            <div className="muted text-fine">{catalog?.error ? "读不到站点设置" : "正在加载设置分区…"}</div>
          )}
          {filteredSections.length === 0 && sections.length > 0 && (
            <div className="muted text-fine">没有匹配的设置分区</div>
          )}
        </div>
      </nav>
      {blockForSiteScope ? (
        <section className="settings-body" aria-label={title}>
          <div className="settings-body-inner">
            <SiteScopeEmptyState feature="站点设置" />
          </div>
        </section>
      ) : active && (
        <section className="settings-body" aria-label={active.title}>
          <div className="settings-body-inner">
            <Button variant="ghost" className="settings-back" onClick={() => go("")}><ChevronLeft aria-hidden />{title}</Button>
            <div className="settings-header">
              <div className="settings-header-text">
                <h2 className="settings-title">{active.title}</h2>
              </div>
              <InlineStack density="compact" wrap>
                {dirty && <Badge variant="soft" tone="warn">有未保存改动</Badge>}
                {stepUpEnabled && "step_up" in active && active.step_up && (
                  <Badge variant="soft" tone="info"><Lock aria-hidden />保存需二次验证</Badge>
                )}
              </InlineStack>
            </div>
            {!site ? <PersonalSection key={active.id} id={active.id} />
              : active.id === builtinModulesSection.id ? <BuiltinModulesSection key={active.id} />
              : active.id === ledgerSettingsSection.id ? <LedgerSettingsSection key={active.id} onDirty={markDirty} />
              : <>
                {active.id !== "access-keys" && (
                  <SettingSection
                    key={`${selectedSiteKey}:${active.id}`}
                    id={active.id}
                    siteKey={selectedSiteKey}
                    onDirty={markDirty}
                    onDraftChange={setSectionDraft}
                  />
                )}
                <SectionTools key={`${selectedSiteKey}:${active.id}:tools`} id={active.id} siteKey={selectedSiteKey} draft={sectionDraft} />
              </>}
          </div>
        </section>
      )}
      <ConfirmDialog open={leaving !== undefined} title="放弃未保存的改动" description="这个分区有改动还没保存，离开后会丢失。" confirm="放弃改动" busy={false} error=""
        onClose={() => setLeaving(undefined)} onConfirm={() => {
          const next = leaving ?? "";
          setLeaving(undefined);
          setDirty(false);
          if (next === "__personal__") navigateTo("settings");
          else onSection(next);
        }} />
    </div>
  );
}
