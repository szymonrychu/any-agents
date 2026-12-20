import type { ReactNode } from "react";
import { RailTile } from "@/ui";
import type { IconName } from "@/ui";
import { atLeast, useBreakpoint } from "./breakpoints";
import { PaneHeader } from "./PaneHeader";
import { RailDivider } from "./RailLane";
import { RailStack } from "./RailStack";
import type { RailLevel } from "./RailStack";

export interface PanelTab {
  value: string;
  label: string;
  to: string;
  icon: IconName;
  badge?: ReactNode;
}

export interface TabPanelProps {
  title: string;
  /** Names the sections lane. */
  label: string;
  tabs: PanelTab[];
  active: string;
  /** Tiles at the top of the innermost lane, before a divider: the list lane when the section has one, else the sections. */
  actions?: ReactNode;
  /** The active section's routed list, as a lane of tiles beside the detail. */
  list?: { title: string; content: ReactNode; hint: ReactNode };
  tenant?: ReactNode;
  fill?: boolean;
  /** The open item's own sections, a lane of tiles between the list and the detail. */
  inner?: { title: string; content: ReactNode };
  /** A routed detail; it replaces the section's page in the detail level. */
  detail?: ReactNode;
  /** The page of a section without a list; with a list, what shows under the hint while nothing is open. */
  children?: ReactNode;
}

export function PanelFrame({ fill, children }: { fill?: boolean; children: ReactNode }) {
  const wide = atLeast(useBreakpoint(), "expanded");
  return (
    <div className={fill ? "list-pane tab-panel list-pane--fill" : "list-pane tab-panel"} data-wide={wide ? "" : undefined}>
      {children}
    </div>
  );
}

export function TabPanel({ title, label, tabs, active, actions, list, inner, tenant, fill, detail, children }: TabPanelProps) {
  const lead = actions && (
    <>
      {actions}
      <RailDivider />
    </>
  );
  const sections = (
    <>
      {tabs.map((t) => (
        <RailTile key={t.value} href={t.to} label={t.label} icon={t.icon} badge={t.badge} selected={t.value === active} />
      ))}
      {!list && actions && (
        <>
          <RailDivider />
          {actions}
        </>
      )}
    </>
  );
  const home = tabs.find((t) => t.value === active)?.to ?? tabs[0]!.to;
  const levels: RailLevel[] = [{ id: "sections", kind: "lane", title: label, href: tabs[0]!.to, content: sections }];
  if (list) levels.push({ id: "list", kind: "lane", title: list.title, href: home, content: <>{lead}{list.content}</> });
  if (inner) levels.push({ id: "inner", kind: "lane", title: inner.title, href: home, content: inner.content });
  if (detail) levels.push({ id: "detail", kind: "detail", title, href: home, content: <div className="list-pane tab-panel">{detail}</div> });
  else if (!list) {
    levels.push({
      id: "detail",
      kind: "detail",
      title,
      href: home,
      content: (
        <div className={fill ? "list-pane tab-panel list-pane--fill" : "list-pane tab-panel"}>
          <PaneHeader title={title} />
          <div className="pane-tenant">{tenant}</div>
          <div className={fill ? "panel-fill" : undefined}>{children}</div>
        </div>
      ),
    });
  }
  const placeholder = list && (
    <div className="panel-hint">
      {tenant}
      <p className="type-body-medium">{list.hint}</p>
      {children}
    </div>
  );
  return <RailStack label={title} levels={levels} placeholder={placeholder} />;
}
