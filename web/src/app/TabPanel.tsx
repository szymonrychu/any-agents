import { useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { Button, Tabs } from "@/ui";
import { PaneHeader } from "./PaneHeader";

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

export function TabPanel({ title, label, tabs, active, actions, tenant, fill, detail, children }: TabPanelProps) {
  const navigate = useNavigate();
  return (
    <div className={fill && !detail ? "list-pane list-pane--fill" : "list-pane"}>
      {!detail && <PaneHeader title={title} actions={actions} />}
      {!detail && <div className="pane-tenant">{tenant}</div>}
      <Tabs label={label} tabs={tabs.map((t) => ({ value: t.value, label: t.label }))} value={active} onChange={(v) => void navigate({ to: tabs.find((t) => t.value === v)!.to })} />
      {detail ? (
        <>
          <div className="pane-back">
            <Button variant="text" icon="arrow_back" onClick={() => void navigate({ to: detail.back })}>
              {detail.backLabel}
            </Button>
          </div>
          {detail.content}
        </>
      ) : (
        <div role="tabpanel" className={fill ? "panel-fill" : undefined}>
          {children}
        </div>
      )}
    </div>
  );
}
