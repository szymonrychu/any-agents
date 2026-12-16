import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { useCallback, useEffect, useRef, useState } from "react";
import { IconButton, NavigationBar, NavigationRail, Tooltip, TopAppBar } from "@/ui";
import type { NavDestination } from "@/ui";
import { atLeast, useBreakpoint } from "./breakpoints";
import { BAR_DESTINATIONS, DESTINATIONS, destinationFor } from "./nav";
import { nextRailMode, useRailMode } from "./navPrefs";
import { ShellProvider, documentTitle, useShellState } from "./shellContext";
import type { ShellView } from "./shellContext";
import "./shell.css";

/** True while typing: shortcuts must not fire. */
export function isTypingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || target.isContentEditable) return true;
  // Shadow-DOM fields report their host.
  return /^M3E-(SELECT|SEARCH|FORM-FIELD|AUTOCOMPLETE)/.test(tag);
}

/** After a route change, focus moves to the page's h1 as soon as it exists. */
function useFocusHeadingOnNavigate(pathname: string, modalOpen: boolean) {
  const first = useRef(true);
  const lastNav = useRef(0);
  // Closing the modal rail hands focus back to the menu button; after a navigation the heading wins.
  useEffect(() => {
    if (modalOpen || Date.now() - lastNav.current > 1500) return;
    document.querySelector<HTMLElement>("h1[data-page-heading]")?.focus({ preventScroll: true });
  }, [modalOpen]);
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    lastNav.current = Date.now();
    let focused: HTMLElement | null = null;
    const tryFocus = () => {
      const h = document.querySelector<HTMLElement>("h1[data-page-heading]");
      if (!h) return;
      // Lazy screens re-render after the first paint; keep the focus on the heading until the user moves it.
      const lost = !document.activeElement || document.activeElement === document.body;
      if (focused !== h && (focused === null || lost)) {
        focused = h;
        h.focus({ preventScroll: true });
      }
    };
    const mo = new MutationObserver(tryFocus);
    mo.observe(document.body, { childList: true, subtree: true });
    tryFocus();
    const t = setTimeout(() => mo.disconnect(), 2500);
    return () => {
      mo.disconnect();
      clearTimeout(t);
    };
  }, [pathname]);
}

export function Shell() {
  const bp = useBreakpoint();
  const [railMode, setRailMode] = useRailMode();
  const { pathname } = useLocation();
  // The modal rail belongs to one place on one narrow window: navigating or growing the window closes it.
  const [modalAt, setModalAt] = useState<string | null>(null);
  const navigate = useNavigate();
  const { api, barHidden, backClaimed, title } = useShellState();
  const [leadEl, setLeadEl] = useState<HTMLElement | null>(null);
  const [titleEl, setTitleEl] = useState<HTMLElement | null>(null);
  const [trailEl, setTrailEl] = useState<HTMLElement | null>(null);
  const dialogRef = useRef<HTMLDialogElement>(null);

  const dest = destinationFor(pathname);
  const compact = bp === "compact";
  const medium = bp === "medium";
  const wide = atLeast(bp, "expanded");
  const railVisible = medium || (wide && railMode !== "hidden");
  const railExpanded = wide && railMode === "expanded";
  const barMode = compact || medium;
  const railHidden = wide && railMode === "hidden";
  const showBar = compact && !barHidden;


  useEffect(() => {
    document.title = documentTitle(title, dest?.label ?? null);
  }, [title, dest]);

  const modalOpen = compact && modalAt === pathname;
  const setModalOpen = useCallback((open: boolean | ((o: boolean) => boolean)) => {
    setModalAt((at) => {
      const was = at === pathname;
      const next = typeof open === "function" ? open(was) : open;
      return next ? pathname : null;
    });
  }, [pathname]);
  useEffect(() => {
    const d = dialogRef.current;
    if (!d) return;
    if (modalOpen && !d.open) d.showModal();
    if (!modalOpen && d.open) d.close();
  }, [modalOpen]);

  useFocusHeadingOnNavigate(pathname, modalOpen);

  const onNavigate = useCallback((item: NavDestination) => void navigate({ to: item.href }), [navigate]);

  const openNavigation = useCallback(() => {
    if (compact) setModalOpen(true);
    else setRailMode("expanded");
  }, [compact, setModalOpen, setRailMode]);

  // "[" cycles the rail on wide windows and opens or closes the modal rail on phones.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "[" || e.ctrlKey || e.metaKey || e.altKey || isTypingTarget(e.target)) return;
      if (compact) setModalOpen((o) => !o);
      else if (wide) setRailMode(nextRailMode(railMode));
      else return;
      e.preventDefault();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [compact, wide, railMode, setRailMode, setModalOpen]);

  const railHeader = wide ? (
    <IconButton
      key="toggle"
      icon={railExpanded ? "menu_open" : "menu"}
      label={railExpanded ? "Collapse navigation" : "Expand navigation"}
      aria-keyshortcuts="["
      className="shell__rail-toggle"
      onClick={() => setRailMode(railExpanded ? "collapsed" : "expanded")}
    />
  ) : null;

  const menuButton = (
    <Tooltip text="Navigation" position="below">
      <IconButton icon="menu" label="Open navigation" aria-keyshortcuts="[" onClick={openNavigation} />
    </Tooltip>
  );
  const view: ShellView = { barMode, leadEl, titleEl, trailEl, inlineMenu: railHidden ? menuButton : null };

  return (
    <ShellProvider api={api} view={view}>
      <div className="shell" data-bp={bp} data-topbar={barMode} data-rail={railVisible ? (railExpanded ? "expanded" : "collapsed") : "none"} data-bar={showBar}>
        <a className="shell__skip type-label-large" href="#main">
          Skip to content
        </a>

        {barMode && (
          <header className="shell__top" data-leading={compact || backClaimed ? "" : undefined}>
            <TopAppBar
              leading={
                <span ref={setLeadEl} className="shell__lead">
                  {compact && !backClaimed ? menuButton : null}
                </span>
              }
              title={<span ref={setTitleEl} className="shell__title" />}
              trailing={<span ref={setTrailEl} className="shell__trail" />}
            />
          </header>
        )}

        {railVisible && (
          <div className="shell__rail">
            <NavigationRail
              label="Main"
              items={DESTINATIONS}
              selectedId={dest?.id ?? null}
              onNavigate={onNavigate}
              expanded={railExpanded}
              header={railHeader}
            />
            {wide && (
              <div className="shell__rail-foot">
                <IconButton
                  icon="left_panel_close"
                  label="Hide navigation"
                  aria-keyshortcuts="["
                  onClick={() => setRailMode("hidden")}
                />
              </div>
            )}
          </div>
        )}

        <main id="main" className="shell__main" tabIndex={-1}>
          <Outlet />
        </main>

        {showBar && (
          <div className="shell__bar">
            <NavigationBar label="Main" items={BAR_DESTINATIONS} selectedId={dest?.id ?? null} onNavigate={onNavigate} />
          </div>
        )}

        <dialog
          ref={dialogRef}
          className="shell__modal-rail"
          aria-label="Navigation"
          onClose={() => setModalOpen(false)}
          onClick={(e) => {
            if (e.target === e.currentTarget) setModalOpen(false);
          }}
        >
          {modalOpen && (
            <NavigationRail
              label="All sections"
              items={DESTINATIONS}
              selectedId={dest?.id ?? null}
              onNavigate={onNavigate}
              expanded
              header={<IconButton key="close" icon="menu_open" label="Close navigation" onClick={() => setModalOpen(false)} />}
            />
          )}
        </dialog>
      </div>
    </ShellProvider>
  );
}
