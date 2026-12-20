import { createContext, use, useEffect, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { APP_NAME } from "./config";

interface ShellApi {
  hideNavBar: (hidden: boolean) => () => void;
  setTitle: (title: string | null) => void;
  /** A pane header with a back arrow took the menu button's place in the top app bar. */
  claimBack: () => () => void;
  /** A rail stack with this many feature lanes is on screen; the main rail yields to them until expanded. */
  claimLanes: (count: number) => () => void;
  toggleRails: () => void;
}

/** What pane headers need to know about the shell. Changes with the window. */
export interface ShellView {
  /** Compact and medium: the top app bar holds the page title and is the h1. */
  barMode: boolean;
  /** Elements of the top app bar that pane headers render into. */
  leadEl: HTMLElement | null;
  titleEl: HTMLElement | null;
  trailEl: HTMLElement | null;
  /** The global hamburger: every lane side by side, or only the innermost one. */
  railsExpanded: boolean;
}

const ApiCtx = createContext<ShellApi | null>(null);
const ViewCtx = createContext<ShellView>({ barMode: false, leadEl: null, titleEl: null, trailEl: null, railsExpanded: false });

const RAIL_KEY = "console.rail.v1";

function readExpanded(): boolean {
  try {
    return localStorage.getItem(RAIL_KEY) === "expanded";
  } catch {
    return false;
  }
}

function writeExpanded(expanded: boolean) {
  try {
    localStorage.setItem(RAIL_KEY, expanded ? "expanded" : "collapsed");
  } catch {
    /* storage is unavailable; the choice lasts until the page closes */
  }
}

/** State the shell reads: details that asked for the bar to go, the title override, back claims, lanes on screen, the hamburger. */
export function useShellState() {
  const [hiders, setHiders] = useState(0);
  const [backs, setBacks] = useState(0);
  const [lanes, setLanes] = useState(0);
  const [railsExpanded, setRailsExpanded] = useState(readExpanded);
  const [title, setTitle] = useState<string | null>(null);
  const api = useMemo<ShellApi>(
    () => ({
      hideNavBar: (hidden) => {
        if (!hidden) return () => {};
        setHiders((n) => n + 1);
        return () => setHiders((n) => n - 1);
      },
      setTitle,
      claimBack: () => {
        setBacks((n) => n + 1);
        return () => setBacks((n) => n - 1);
      },
      claimLanes: (count) => {
        setLanes((n) => n + count);
        return () => setLanes((n) => n - count);
      },
      toggleRails: () =>
        setRailsExpanded((e) => {
          writeExpanded(!e);
          return !e;
        }),
    }),
    [],
  );
  return { api, barHidden: hiders > 0, backClaimed: backs > 0, title, lanes, railsExpanded };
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
