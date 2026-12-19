import { M3eAppBar as RawM3eAppBar } from "@m3e/react/app-bar";
import { M3eNavBar as RawM3eNavBar, M3eNavItem as RawM3eNavItem } from "@m3e/react/nav-bar";
import { M3eNavRail as RawM3eNavRail } from "@m3e/react/nav-rail";
import { M3eToolbar as RawM3eToolbar } from "@m3e/react/toolbar";
import { useEffect, useRef } from "react";
import type { ReactNode } from "react";
import { loose } from "./common";
import type { CommonProps, ElementRef } from "./common";
import { Icon } from "./Icon";
import type { IconName } from "./icon-names";

const M3eAppBar = loose(RawM3eAppBar);
const M3eNavBar = loose(RawM3eNavBar);
const M3eNavItem = loose(RawM3eNavItem);
const M3eNavRail = loose(RawM3eNavRail);
const M3eToolbar = loose(RawM3eToolbar);

export interface TopAppBarProps extends CommonProps {
  /** Usually a menu IconButton. */
  leading?: ReactNode;
  title: ReactNode;
  trailing?: ReactNode;
  ref?: ElementRef;
}

export function TopAppBar({ leading, title, trailing, ...rest }: TopAppBarProps) {
  return (
    <M3eAppBar size="small" {...rest}>
      {leading && <span slot="leading">{leading}</span>}
      <span slot="title">{title}</span>
      {trailing && <span slot="trailing">{trailing}</span>}
    </M3eAppBar>
  );
}

export interface NavDestination {
  id: string;
  label: string;
  icon: IconName;
  href: string;
}

interface NavProps extends CommonProps {
  items: readonly NavDestination[];
  selectedId: string | null;
  onNavigate: (item: NavDestination) => void;
  /** Names the navigation landmark. */
  label: string;
}

function joinRefs(own: { current: HTMLElement | null }, outer: ElementRef | undefined, el: HTMLElement | null) {
  own.current = el;
  if (typeof outer === "function") outer(el);
  else if (outer) (outer as { current: HTMLElement | null }).current = el;
}

/**
 * m3e gives its navigation one tab stop and moves between the destinations with arrow keys. Every destination and
 * every control in the landmark is a link or a button, so each is a Tab stop, in visual order; arrow keys stay as an extra.
 */
function useEveryChildTabStop() {
  const ref = useRef<HTMLElement | null>(null);
  useEffect(() => {
    const host = ref.current;
    if (!host) return;
    const fix = () => {
      for (const c of host.children) if (c instanceof HTMLElement && c.localName !== "m3e-tooltip" && c.getAttribute("tabindex") !== "0") c.setAttribute("tabindex", "0");
    };
    fix();
    const mo = new MutationObserver(fix);
    mo.observe(host, { attributes: true, attributeFilter: ["tabindex"], subtree: true, childList: true });
    return () => mo.disconnect();
  }, []);
  return ref;
}

function Item({ item, selected, onNavigate }: { item: NavDestination; selected: boolean; onNavigate: NavProps["onNavigate"] }) {
  const ref = useRef<HTMLElement>(null);
  // m3e links navigate in an async click handler that runs before any bubbling listener, so the single-page
  // navigation has to cancel the click in the capture phase.
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const onClick = (e: MouseEvent) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
      e.preventDefault();
      onNavigate(item);
    };
    el.addEventListener("click", onClick, { capture: true });
    return () => el.removeEventListener("click", onClick, { capture: true });
  }, [item, onNavigate]);
  return (
    <M3eNavItem ref={ref} href={item.href} selected={selected} aria-current={selected ? "page" : undefined}>
      <Icon slot="icon" name={item.icon} />
      <Icon slot="selected-icon" name={item.icon} filled />
      {item.label}
    </M3eNavItem>
  );
}

export interface NavigationBarProps extends NavProps {
  ref?: ElementRef;
}

/** Material navigation bar: 3 to 5 destinations, compact windows only. Mode is set here, not by m3e's auto breakpoints. */
export function NavigationBar({ items, selectedId, onNavigate, label, ref, ...rest }: NavigationBarProps) {
  const own = useEveryChildTabStop();
  return (
    <M3eNavBar ref={(el: HTMLElement | null) => joinRefs(own, ref, el)} mode="compact" aria-label={label} {...rest}>
      {items.map((it) => (
        <Item key={it.id} item={it} selected={it.id === selectedId} onNavigate={onNavigate} />
      ))}
    </M3eNavBar>
  );
}

export interface NavigationRailProps extends NavProps {
  expanded: boolean;
  /** Controls above the destinations: menu toggle, FAB. */
  header?: ReactNode;
  ref?: ElementRef;
}

export function NavigationRail({ items, selectedId, onNavigate, label, expanded, header, ref, ...rest }: NavigationRailProps) {
  const own = useEveryChildTabStop();
  return (
    <M3eNavRail ref={(el: HTMLElement | null) => joinRefs(own, ref, el)} mode={expanded ? "expanded" : "compact"} aria-label={label} {...rest}>
      {header}
      {items.map((it) => (
        <Item key={it.id} item={it} selected={it.id === selectedId} onNavigate={onNavigate} />
      ))}
    </M3eNavRail>
  );
}

export interface ToolbarProps extends CommonProps {
  /** Names the toolbar. */
  label: string;
  children: ReactNode;
  ref?: ElementRef;
}

/** Docked toolbar: full width, square corners, for the approve bar and the message field. */
export function Toolbar({ label, children, className, ...rest }: ToolbarProps) {
  return (
    <M3eToolbar shape="square" role="toolbar" aria-label={label} className={["ui-toolbar-docked", className].filter(Boolean).join(" ")} {...rest}>
      {children}
    </M3eToolbar>
  );
}
