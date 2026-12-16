import { createContext, createElement, use, useEffect } from "react";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import { IconButton } from "@/ui";
import { useShellApi, useShellView } from "./shellContext";
import "./paneHeader.css";

export interface PaneInfo {
  role: "page" | "list" | "detail";
  /** Heading level of this pane's title. The first pane of a window is h1 unless a detail sits beside it. */
  level: "h1" | "h2";
  /** False for a pane that is mounted but hidden; it renders no header. */
  active: boolean;
  /** The first pane shows the menu button inline when the rail is hidden. */
  first: boolean;
  /** One-pane windows: the detail's way back to the list. */
  onBack?: () => void;
  backLabel?: string;
  /** The pane's content has scrolled under its header. */
  scrolled: boolean;
}

export const DEFAULT_PANE: PaneInfo = { role: "page", level: "h1", active: true, first: true, scrolled: false };

export const PaneContext = createContext<PaneInfo>(DEFAULT_PANE);

export function usePane(): PaneInfo {
  return use(PaneContext);
}

export interface PaneHeaderProps {
  /** The title. On compact and medium windows it is shown in the top app bar. */
  title: string;
  subtitle?: ReactNode;
  /** Replaces the default leading element (the inline menu button when the rail is hidden). */
  leading?: ReactNode;
  /** Buttons at the end of the row. */
  actions?: ReactNode;
  /** Overrides the pane's scrolled state. */
  scrolled?: boolean;
  /** Overrides the heading level given by the pane. */
  level?: "h1" | "h2";
}

/**
 * Header row of a pane: title (the heading), subtitle, leading element, actions, scrolled state.
 * Compact and medium windows have one pane, so it renders into the top app bar and becomes its title and h1,
 * with a back arrow in place of the menu button when the pane is a detail. Wider windows show it inline
 * at the top of the pane.
 */
export function PaneHeader({ title, subtitle, leading, actions, scrolled, level }: PaneHeaderProps) {
  const pane = usePane();
  const view = useShellView();
  const api = useShellApi();
  const lvl = level ?? pane.level;
  const bar = view.barMode;
  const back = bar && pane.active && pane.onBack;

  useEffect(() => {
    if (pane.active && lvl === "h1") {
      api?.setTitle(title);
      return () => api?.setTitle(null);
    }
  }, [api, pane.active, lvl, title]);

  useEffect(() => (back ? api?.claimBack() : undefined), [api, back]);

  if (!pane.active) return null;

  const heading = (
    <div className="pane-header__text">
      {createElement(
        lvl,
        { tabIndex: -1, className: "type-title-large pane-header__title", ...(lvl === "h1" ? { "data-page-heading": true } : {}) },
        title,
      )}
      {subtitle && (
        <div className="type-body-medium pane-header__subtitle" title={typeof subtitle === "string" ? subtitle : undefined}>
          {subtitle}
        </div>
      )}
    </div>
  );

  if (bar) {
    if (!view.titleEl) return null;
    return (
      <>
        {pane.onBack && view.leadEl &&
          createPortal(<IconButton icon="arrow_back" label={pane.backLabel ?? "Back to the list"} onClick={pane.onBack} />, view.leadEl)}
        {createPortal(heading, view.titleEl)}
        {actions && view.trailEl && createPortal(actions, view.trailEl)}
      </>
    );
  }

  return (
    <header className="pane-header" data-scrolled={(scrolled ?? pane.scrolled) ? "" : undefined}>
      {leading ?? (pane.first ? view.inlineMenu : null)}
      {heading}
      {actions && <div className="pane-header__actions">{actions}</div>}
    </header>
  );
}
