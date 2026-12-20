import { createContext, use, useEffect, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { APP_NAME } from "./config";

interface ShellApi {
  hideNavBar: (hidden: boolean) => () => void;
  /** Nested rails are collapsed, so the main rail collapses the same way. */
  foldMenu: (folded: boolean) => () => void;
  setTitle: (title: string | null) => void;
  /** A pane header with a back arrow took the menu button's place in the top app bar. */
  claimBack: () => () => void;
}

/** What pane headers need to know about the shell. Changes with the window. */
export interface ShellView {
  /** Compact and medium: the top app bar holds the page title and is the h1. */
  barMode: boolean;
  /** Elements of the top app bar that pane headers render into. */
  leadEl: HTMLElement | null;
  titleEl: HTMLElement | null;
  trailEl: HTMLElement | null;
}

const ApiCtx = createContext<ShellApi | null>(null);
const ViewCtx = createContext<ShellView>({ barMode: false, leadEl: null, titleEl: null, trailEl: null });

/** State the shell reads: details that asked for the bar to go, the title override, back claims. */
export function useShellState() {
  const [hiders, setHiders] = useState(0);
  const [folders, setFolders] = useState(0);
  const [backs, setBacks] = useState(0);
  const [title, setTitle] = useState<string | null>(null);
  const api = useMemo<ShellApi>(
    () => ({
      hideNavBar: (hidden) => {
        if (!hidden) return () => {};
        setHiders((n) => n + 1);
        return () => setHiders((n) => n - 1);
      },
      foldMenu: (folded) => {
        if (!folded) return () => {};
        setFolders((n) => n + 1);
        return () => setFolders((n) => n - 1);
      },
      setTitle,
      claimBack: () => {
        setBacks((n) => n + 1);
        return () => setBacks((n) => n - 1);
      },
    }),
    [],
  );
  return { api, barHidden: hiders > 0, menuFolded: folders > 0, backClaimed: backs > 0, title };
}

export function ShellProvider({ api, view, children }: { api: ShellApi; view: ShellView; children: ReactNode }) {
  return (
    <ApiCtx value={api}>
      <ViewCtx value={view}>{children}</ViewCtx>
    </ApiCtx>
  );
}

export function useShellApi(): ShellApi | null {
  return use(ApiCtx);
}

export function useShellView(): ShellView {
  return use(ViewCtx);
}

/**
 * Details call this so the navigation bar gives its place to what the detail needs (message field,
 * approve bar) on compact windows. Wider windows have no bar, so it does nothing there.
 */
export function useHideNavBar(active = true): void {
  const shell = useShellApi();
  useEffect(() => shell?.hideNavBar(active), [shell, active]);
}

export function useFoldMenu(folded: boolean): void {
  const shell = useShellApi();
  useEffect(() => shell?.foldMenu(folded), [shell, folded]);
}

/** Sets the tab title, for example "2 need you - Dashboard". Without it the shell uses the section name. */
export function usePageTitle(title: string): void {
  const shell = useShellApi();
  useEffect(() => {
    shell?.setTitle(title);
    return () => shell?.setTitle(null);
  }, [shell, title]);
}

export function documentTitle(override: string | null, section: string | null): string {
  const t = override ?? section;
  return t ? t : APP_NAME;
}
