import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { useCallback, useEffect, useRef, useState } from "react";
import { IconButton, NavigationBar, NavigationRail, Tooltip, TopAppBar } from "@/ui";
import type { NavDestination } from "@/ui";
import { atLeast, useBreakpoint } from "./breakpoints";
import { isTypingTarget } from "./keyboard";
import { BAR_DESTINATIONS, DESTINATIONS, destinationFor } from "./nav";
import { FoldedRail, RailToggle } from "./RailToggle";
import { ShellProvider, documentTitle, useShellState } from "./shellContext";
import type { ShellView } from "./shellContext";
import "./shell.css";

const RAIL_ID = "main-rail";
const RAIL_BODY_ID = "main-rail-body";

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
  const [railAt, setRailAt] = useState<string | null>(null);
  const { pathname } = useLocation();
  // The modal rail belongs to one place on one narrow window: navigating or growing the window closes it.
  const [modalAt, setModalAt] = useState<string | null>(null);
  const navigate = useNavigate();
  const { api, barHidden, menuFolded, backClaimed, title } = useShellState();
  const [leadEl, setLeadEl] = useState<HTMLElement | null>(null);
  const [titleEl, setTitleEl] = useState<HTMLElement | null>(null);
  const [trailEl, setTrailEl] = useState<HTMLElement | null>(null);
  const dialogRef = useRef<HTMLDialogElement>(null);

  const dest = destinationFor(pathname);
  const compact = bp === "compact";
  const medium = bp === "medium";
  const wide = atLeast(bp, "expanded");
  const railVisible = medium || wide;
  const railExpanded = railVisible && railAt === pathname;
  const railFolded = railVisible && menuFolded && !railExpanded;
  const barMode = compact || medium;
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

  const refocusToggle = useRef(false);
  const toggleRail = useCallback(() => {
    refocusToggle.current = !!document.activeElement?.closest(`#${RAIL_ID}`);
    setRailAt((at) => (at === pathname ? null : pathname));
  }, [pathname]);
  useEffect(() => {
    if (!refocusToggle.current) return;
    refocusToggle.current = false;
    const id = requestAnimationFrame(() => document.querySelector<HTMLElement>(`#${RAIL_ID} .rail-toggle`)?.focus());
    return () => cancelAnimationFrame(id);
  }, [railFolded, railExpanded]);

  const onNavigate = useCallback((item: NavDestination) => void navigate({ to: item.href }), [navigate]);

  // "[" toggles the rail on medium and wide windows and opens or closes the modal rail on phones.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "[" || e.ctrlKey || e.metaKey || e.altKey || isTypingTarget(e.target)) return;
      if (compact) setModalOpen((o) => !o);
      else if (railVisible) toggleRail();
      else return;
      e.preventDefault();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [compact, railVisible, toggleRail, setModalOpen]);

  const railHeader = railVisible ? (
    <RailToggle key="toggle" name={menuFolded ? "Menu" : "Navigation"} expanded={railExpanded} controls={RAIL_ID} shortcut="[" onToggle={toggleRail} />
  ) : null;

  const menuButton = (
    <Tooltip text="Navigation" position="below">
      <IconButton icon="menu" label="Open navigation" aria-keyshortcuts="[" onClick={() => setModalOpen(true)} />
    </Tooltip>
  );
  const view: ShellView = { barMode, leadEl, titleEl, trailEl };

  return (
    <ShellProvider api={api} view={view}>
      <div className="shell" data-bp={bp} data-topbar={barMode} data-rail={railVisible ? (railFolded ? "folded" : railExpanded ? "expanded" : "collapsed") : "none"} data-bar={showBar}>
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
          <div id={RAIL_ID} className="shell__rail">
            {railFolded ? (
              <FoldedRail name="Menu" expanded={false} controls={RAIL_BODY_ID} shortcut="[" onToggle={toggleRail}>
                <div id={RAIL_BODY_ID} hidden />
              </FoldedRail>
            ) : (
              <NavigationRail
                label="Main"
                items={DESTINATIONS}
                selectedId={dest?.id ?? null}
                onNavigate={onNavigate}
                expanded={railExpanded}
                header={railHeader}
              />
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
