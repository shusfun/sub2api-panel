import {useEffect, useMemo, useState} from "react";
import {navigateTo} from "@/app/route";
import {FilterBar, Segmented, WorkspaceContent, WorkspaceStage} from "@/ui";
import {ChannelMonitor} from "./channel-monitor";
import {PatrolPolicyDialog, ProbeTemplatesDialog, type PatrolDialogTarget} from "./patrol-admin";
import {PublicPatrolSection} from "./patrol-board";
import {PatrolPlansTable} from "./patrol-plans-table";

export {PublicPatrolSection};

type PatrolView = "patrol" | "plans" | "monitor";

export function PatrolWorkspace({
  admin,
  monitorEnabled = false,
  queryString = "",
}: {
  admin: boolean;
  monitorEnabled?: boolean;
  queryString?: string;
}) {
  const [view, setView] = useState<PatrolView>(() => {
    const tab = new URLSearchParams(queryString).get("tab");
    if (admin && tab === "plans") return "plans";
    if (monitorEnabled && tab === "monitor") return "monitor";
    return "patrol";
  });
  const [revision, revise] = useState(0);
  const [editing, setEditing] = useState<PatrolDialogTarget>();
  const [templatesOpen, setTemplatesOpen] = useState(false);

  const viewOptions = useMemo(() => {
    const opts: [PatrolView, string][] = [["patrol", "健康看板"]];
    if (admin) opts.push(["plans", "计划管理"]);
    if (monitorEnabled) opts.push(["monitor", "官方渠道监控"]);
    return opts;
  }, [admin, monitorEnabled]);

  useEffect(() => {
    if (!admin || !queryString) return;
    const params = new URLSearchParams(queryString);
    const newAccount = Number(params.get("new_account") ?? 0);
    const newGroup = Number(params.get("new_group") ?? 0);
    const editID = Number(params.get("edit") ?? 0);
    const tab = params.get("tab");
    if (tab === "plans") setView("plans");
    if (editID > 0) {
      setView("plans");
      setEditing({mode: "edit", policyID: editID});
    } else if (newAccount > 0) {
      setView("plans");
      setEditing({mode: "new", targetType: "account", accountID: newAccount});
    } else if (newGroup > 0) {
      setView("plans");
      setEditing({mode: "new", targetType: "group", groupID: newGroup});
    }
  }, [admin, queryString]);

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
        <ChannelMonitor admin={admin} />
      ) : admin && view === "plans" ? (
        <WorkspaceContent>
          <PatrolPlansTable
            revision={revision}
            onNew={() => setEditing({mode: "new"})}
            onEdit={pid => setEditing({mode: "edit", policyID: pid})}
            onOpenTemplates={() => setTemplatesOpen(true)}
            onChanged={() => revise(v => v + 1)}
          />
        </WorkspaceContent>
      ) : (
        <WorkspaceContent>
          <PublicPatrolSection
            publicMode={false}
            admin={admin}
            revision={revision}
            onEditPolicy={admin ? pid => setEditing(pid ? {mode: "edit", policyID: pid} : {mode: "new"}) : undefined}
            onOpenTemplates={admin ? () => setTemplatesOpen(true) : undefined}
          />
        </WorkspaceContent>
      )}

      {admin && (
        <>
          <PatrolPolicyDialog
            target={editing}
            revision={revision}
            onClose={() => setEditing(undefined)}
            onSaved={() => {
              setEditing(undefined);
              revise(v => v + 1);
            }}
          />
          <ProbeTemplatesDialog
            open={templatesOpen}
            onClose={() => setTemplatesOpen(false)}
          />
        </>
      )}
    </WorkspaceStage>
  );
}
