import { useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { Button, Tabs } from "@/ui";
import { atLeast, useBreakpoint } from "./breakpoints";
import { DEFAULT_PANE, PaneContext, PaneHeader } from "./PaneHeader";
import { useShellView } from "./shellContext";

export interface PanelTab {
  value: string;
  label: string;
  to: string;
}

export interface TabPanelProps {
  title: string;
  label: string;
  tabs: PanelTab[];
  active: string;
  actions?: ReactNode;
  tenant?: ReactNode;
  fill?: boolean;
  detail?: { back: string; backLabel: string; content: ReactNode };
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
  const navigate = useNavigate();
  const bar = useShellView().barMode;
  if (detail) {
    const back = () => void navigate({ to: detail.back });
    return (
      <PanelFrame>
        <PaneContext value={{ ...DEFAULT_PANE, onBack: back, backLabel: detail.backLabel }}>
          {!bar && (
            <div className="pane-back">
              <Button variant="text" icon="arrow_back" onClick={back}>
                {detail.backLabel}
              </Button>
            </div>
          )}
          {detail.content}
        </PaneContext>
      </PanelFrame>
    );
  }
  return (
    <PanelFrame fill={fill}>
      <PaneHeader title={title} actions={actions} />
      <div className="pane-tenant">{tenant}</div>
      <Tabs label={label} tabs={tabs.map((t) => ({ value: t.value, label: t.label }))} value={active} onChange={(v) => void navigate({ to: tabs.find((t) => t.value === v)!.to })} />
      <div role="tabpanel" id={`panel-${active}`} aria-labelledby={`tab-${active}`} className={fill ? "panel-fill" : undefined}>
        {children}
      </div>
    </PanelFrame>
  );
}
