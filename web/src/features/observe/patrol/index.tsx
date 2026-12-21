import {useEffect, useMemo, useState, type ReactNode} from "react";
import {usePageAccess} from "@/app/page-access";
import {navigateTo} from "@/app/route";
import type {SessionInfo} from "@/schemas/auth";
import {FilterBar, Segmented, WorkspaceContent, WorkspaceStage, type SiteGateStatus, type SiteScope} from "@/ui";
import {ChannelMonitor} from "./channel-monitor";
import {PatrolPolicyDialog, type PatrolDialogTarget} from "./patrol-admin";
import {PatrolBoardSection} from "./patrol-board";
import {PatrolPlansTable} from "./patrol-plans-table";
import {listWritablePatrolSites, patrolSingleSiteKey} from "./patrol-scope";
import {ProbeTemplatesDialog} from "./probe-templates-dialog";

type PatrolView = "patrol" | "plans" | "monitor";

export function PatrolSiteWriteGate({
  siteKey,
  fallback = null,
  children,
}: {
  siteKey: string;
  fallback?: ReactNode;
  children: ReactNode;
}) {
  const access = usePageAccess("patrol", siteKey);
  return access.can("write") ? <>{children}</> : <>{fallback}</>;
}

export function PatrolWorkspace({
  session,
  scope,
  sites = [],
  fixedSiteKey,
  monitorEnabled = false,
  queryString = "",
}: {
  session?: SessionInfo | null;
  scope?: SiteScope;
  sites?: readonly SiteGateStatus[];
  fixedSiteKey?: string;
  monitorEnabled?: boolean;
  queryString?: string;
}) {
  const singleSite = patrolSingleSiteKey(scope, fixedSiteKey);
  const singleAccess = usePageAccess("patrol", singleSite);
  const writableSites = useMemo(() => {
    const listed = listWritablePatrolSites(session, sites);
    if (singleSite && singleAccess.can("write") && !listed.some(s => s.site_key === singleSite)) {
      return [{site_key: singleSite, name: singleSite}, ...listed];
    }
    return listed;
  }, [session, sites, singleSite, singleAccess]);

  const canWrite = singleSite ? singleAccess.can("write") : writableSites.length > 0;
  const [view, setView] = useState<PatrolView>(() => {
    const tab = new URLSearchParams(queryString).get("tab");
    if (canWrite && tab === "plans") return "plans";
    if (monitorEnabled && tab === "monitor") return "monitor";
    return "patrol";
  });
  const [revision, revise] = useState(0);
  const [editing, setEditing] = useState<PatrolDialogTarget>();
  const [templatesOpen, setTemplatesOpen] = useState(false);

  const viewOptions = useMemo(() => {
    const opts: [PatrolView, string][] = [["patrol", "健康看板"]];
    if (canWrite) opts.push(["plans", "计划管理"]);
    if (monitorEnabled) opts.push(["monitor", "官方渠道监控"]);
    return opts;
  }, [canWrite, monitorEnabled]);

  useEffect(() => {
    if (!canWrite && view === "plans") {
      setView("patrol");
    }
  }, [canWrite, view]);

  useEffect(() => {
    if (!canWrite || !queryString) return;
    const params = new URLSearchParams(queryString);
    const newAccount = Number(params.get("new_account") ?? 0);
    const newGroup = Number(params.get("new_group") ?? 0);
    const editID = Number(params.get("edit") ?? 0);
    const editSiteKey = (params.get("site_key") ?? params.get("site") ?? singleSite).trim();
    const tab = params.get("tab");
    if (tab === "plans") setView("plans");
    if (editID > 0) {
      setView("plans");
      setEditing({mode: "edit", policyID: editID, siteKey: editSiteKey});
    } else if (newAccount > 0) {
      setView("plans");
      setEditing({mode: "new", siteKey: editSiteKey, targetType: "account", accountID: newAccount});
    } else if (newGroup > 0) {
      setView("plans");
      setEditing({mode: "new", siteKey: editSiteKey, targetType: "group", groupID: newGroup});
    }
  }, [canWrite, queryString, singleSite]);

  const showBar = viewOptions.length > 1;

  return (
    <WorkspaceStage flush={showBar}>
      {showBar && (
        <FilterBar sticky>
          <div className="obs-filter-row">
            <Segmented
              label="渠道健康视角"
              value={view}
              options={viewOptions}
              onChange={next => {
                setView(next);
                const nextParams = Object.fromEntries(new URLSearchParams(queryString));
                if (next === "patrol") delete nextParams.tab;
                else nextParams.tab = next;
                navigateTo("patrol", nextParams, true);
              }}
            />
          </div>
        </FilterBar>
      )}

      {monitorEnabled && view === "monitor" ? (
        <ChannelMonitor canWrite={canWrite} />
      ) : canWrite && view === "plans" ? (
        <WorkspaceContent>
          <PatrolPlansTable
            scope={scope}
            sites={sites}
            fixedSiteKey={fixedSiteKey}
            revision={revision}
            canCreate={canWrite}
            onNew={() => setEditing({mode: "new", siteKey: singleSite})}
            onEdit={(pid, sk) => setEditing({mode: "edit", policyID: pid, siteKey: sk})}
            onOpenTemplates={() => setTemplatesOpen(true)}
            onChanged={() => revise(v => v + 1)}
          />
        </WorkspaceContent>
      ) : (
        <WorkspaceContent>
          <PatrolBoardSection
            scope={scope}
            sites={sites}
            fixedSiteKey={fixedSiteKey}
            revision={revision}
            canCreate={canWrite}
            onEditPolicy={(pid, sk) => setEditing(pid ? {mode: "edit", policyID: pid, siteKey: sk ?? singleSite} : {mode: "new", siteKey: singleSite})}
            onOpenTemplates={canWrite ? () => setTemplatesOpen(true) : undefined}
          />
        </WorkspaceContent>
      )}

      {canWrite && (
        <>
          <PatrolPolicyDialog
            target={editing}
            scope={scope}
            fixedSiteKey={fixedSiteKey}
            allSites={sites}
            writableSites={writableSites}
            revision={revision}
            onClose={() => setEditing(undefined)}
            onSaved={() => {
              setEditing(undefined);
              revise(v => v + 1);
            }}
          />
          <ProbeTemplatesDialog
            open={templatesOpen}
            siteKey={singleSite || writableSites[0]?.site_key || ""}
            onClose={() => setTemplatesOpen(false)}
          />
        </>
      )}
    </WorkspaceStage>
  );
}
