import {createContext, useContext, useMemo, type ReactNode} from "react";
import type {SessionInfo} from "@/schemas/auth";
import {useSiteKey} from "@/ui";
import {getPageAccess, type PageAccess} from "./page-permissions";
import type {LegacyWorkspaceID} from "./route-tables";

type PageAccessContextValue = {
  readonly session: SessionInfo | null;
  readonly siteKey: string;
};

const PageAccessContext = createContext<PageAccessContextValue>({
  session: null,
  siteKey: "",
});

export function PageAccessProvider({
  session,
  siteKey = "",
  children,
}: {
  session: SessionInfo | null;
  siteKey?: string;
  children: ReactNode;
}) {
  const value = useMemo(() => ({session, siteKey}), [session, siteKey]);
  return <PageAccessContext.Provider value={value}>{children}</PageAccessContext.Provider>;
}

export function usePageAccess(pageId: LegacyWorkspaceID, siteKeyOverride?: string): PageAccess {
  const ctx = useContext(PageAccessContext);
  const ambientSiteKey = useSiteKey();
  const effectiveSiteKey = siteKeyOverride ?? (ambientSiteKey || ctx.siteKey);
  return useMemo(
    () => getPageAccess(ctx.session, pageId, effectiveSiteKey),
    [ctx.session, pageId, effectiveSiteKey],
  );
}
