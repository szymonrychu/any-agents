import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { ListDetail } from "@/app/ListDetail";
import { PaneHeader } from "@/app/PaneHeader";
import { useChildSelected } from "@/app/useChildSelected";
import { List, ListItem } from "@/ui";

export interface StubItem {
  to: string;
  label: string;
  supporting?: string;
}

export interface StubListDetailProps {
  base: string;
  title: string;
  items: readonly StubItem[];
  placeholder: string;
  intro?: ReactNode;
}

/** The list-detail frame that the real feature replaces. Two sample rows prove the scaffold. */
export function StubListDetail({ base, title, items, placeholder, intro }: StubListDetailProps) {
  const selected = useChildSelected(base);
  const navigate = useNavigate();
  const { pathname } = useLocation();
  return (
    <ListDetail
      hasSelection={selected}
      backTo={base}
      listLabel={`${title} list`}
      placeholder={<p className="type-body-large">{placeholder}</p>}
      detail={<Outlet />}
      list={
        <div className="list-pane">
          <PaneHeader title={title} />
          {intro}
          <List kind="actions" label={title}>
            {items.map((it) => (
              <ListItem key={it.to} href={it.to} supporting={it.supporting} selected={pathname === it.to || pathname.startsWith(`${it.to}/`)} onClick={(e) => { e.preventDefault(); void navigate({ to: it.to }); }}>
                {it.label}
              </ListItem>
            ))}
          </List>
        </div>
      }
    />
  );
}

export function DetailStub({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <>
      <PaneHeader title={title} />
      <div className="page">
        <div className="page__body">{children}</div>
      </div>
    </>
  );
}
