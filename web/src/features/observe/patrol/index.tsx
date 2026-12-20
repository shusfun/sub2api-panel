import {useEffect, useMemo, useState} from "react";
import {navigateTo} from "@/app/route";
import {FilterBar, Segmented, WorkspaceContent, WorkspaceStage} from "@/ui";
import {ChannelMonitor} from "./channel-monitor";
import {PatrolPolicyDialog, ProbeTemplatesDialog, type PatrolDialogTarget} from "./patrol-admin";
import {PatrolBoardSection} from "./patrol-board";
import {PatrolPlansTable} from "./patrol-plans-table";

type PatrolView = "patrol" | "plans" | "monitor";

export function PatrolWorkspace({
  canWrite = false,
  monitorEnabled = false,
  queryString = "",
}: {
  canWrite?: boolean;
  monitorEnabled?: boolean;
  queryString?: string;
}) {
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
    if (!canWrite || !queryString) return;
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
  }, [canWrite, queryString]);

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
            revision={revision}
            onNew={() => setEditing({mode: "new"})}
            onEdit={pid => setEditing({mode: "edit", policyID: pid})}
            onOpenTemplates={() => setTemplatesOpen(true)}
            onChanged={() => revise(v => v + 1)}
          />
        </WorkspaceContent>
      ) : (
        <WorkspaceContent>
          <PatrolBoardSection
            revision={revision}
            onEditPolicy={canWrite ? pid => setEditing(pid ? {mode: "edit", policyID: pid} : {mode: "new"}) : undefined}
            onOpenTemplates={canWrite ? () => setTemplatesOpen(true) : undefined}
          />
        </WorkspaceContent>
      )}

      {canWrite && (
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
