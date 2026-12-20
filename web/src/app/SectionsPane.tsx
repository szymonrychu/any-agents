import { useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { List, ListItem } from "@/ui";
import { PaneHeader } from "./PaneHeader";

export interface SectionItem {
  value: string;
  label: string;
  to: string;
}

export interface SectionsPaneProps {
  title: string;
  label: string;
  items: SectionItem[];
  active: string;
  actions?: ReactNode;
  tenant?: ReactNode;
  children?: ReactNode;
}

export function SectionsPane({ title, label, items, active, actions, tenant, children }: SectionsPaneProps) {
  const navigate = useNavigate();
  return (
    <div className="list-pane">
      <PaneHeader title={title} actions={actions} />
      <div className="pane-tenant">{tenant}</div>
      <List kind="actions" label={label}>
        {items.map((s) => (
          <ListItem
            key={s.value}
            href={s.to}
            selected={s.value === active}
            onClick={(e) => {
              e.preventDefault();
              void navigate({ to: s.to });
            }}
          >
            {s.label}
          </ListItem>
        ))}
      </List>
      {children}
    </div>
  );
}
