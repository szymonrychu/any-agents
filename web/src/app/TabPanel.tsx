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
  /** Tiles that follow the sections, after a divider. */
  actions?: ReactNode;
  tenant?: ReactNode;
  fill?: boolean;
  /** A routed detail; it replaces the section's page in the detail level. */
  detail?: ReactNode;
  children: ReactNode;
}

export function PanelFrame({ fill, children }: { fill?: boolean; children: ReactNode }) {
  const wide = atLeast(useBreakpoint(), "expanded");
  return (
    <div className={fill ? "list-pane tab-panel list-pane--fill" : "list-pane tab-panel"} data-wide={wide ? "" : undefined}>
      {children}
    </div>
  );
}

export function TabPanel({ title, label, tabs, active, actions, tenant, fill, detail, children }: TabPanelProps) {
  const sections = (
    <>
      {tabs.map((t) => (
        <RailTile key={t.value} href={t.to} label={t.label} icon={t.icon} badge={t.badge} selected={t.value === active} />
      ))}
      {actions && (
        <>
          <RailDivider />
          {actions}
        </>
      )}
    </>
  );
  const page = (
    <div className={fill ? "list-pane tab-panel list-pane--fill" : "list-pane tab-panel"}>
      <PaneHeader title={title} />
      <div className="pane-tenant">{tenant}</div>
      <div className={fill ? "panel-fill" : undefined}>{children}</div>
    </div>
  );
  const levels: RailLevel[] = [
    { id: "sections", kind: "lane", title: label, href: tabs[0]!.to, content: sections },
    { id: "detail", kind: "detail", title, href: tabs.find((t) => t.value === active)?.to ?? tabs[0]!.to, content: detail ? <div className="list-pane tab-panel">{detail}</div> : page },
  ];
  return <RailStack label={title} levels={levels} />;
}
