import {useEffect, useState} from "react";
import {navigateTo} from "@/app/route";
import {Segmented} from "@/ui";
import {PassthroughView} from "./passthrough-view";
import {TlsProfilesView} from "./tls-view";

type RuleView = "passthrough" | "tls";

function readView(queryString: string): RuleView {
  return new URLSearchParams(queryString).get("view") === "tls" ? "tls" : "passthrough";
}

export function UpstreamRulesWorkspace({queryString = ""}: {queryString?: string}) {
  const [view, setView] = useState<RuleView>(() => readView(queryString));

  useEffect(() => {
    setView(readView(queryString));
  }, [queryString]);

  function changeView(next: RuleView) {
    setView(next);
    const params = Object.fromEntries(new URLSearchParams(location.search));
    if (next === "tls") params.view = "tls";
    else delete params.view;
    navigateTo("upstream-rules", params, true);
  }

  const switcher = (
    <Segmented label="上游规则视图" value={view} options={[["passthrough", "错误透传规则"], ["tls", "TLS 指纹档案"]] as const} onChange={changeView} />
  );
  return view === "passthrough" ? <PassthroughView switcher={switcher} /> : <TlsProfilesView switcher={switcher} />;
}
