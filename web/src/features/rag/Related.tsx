import { useNavigate } from "@tanstack/react-router";
import type { MouseEvent, ReactNode } from "react";
import type { RagRelated } from "@/api";
import { Isolate } from "@/ui";
import { addressOf } from "./address";

export function Anchor({ to, children, label }: { to: string; children: ReactNode; label?: string }) {
  const navigate = useNavigate();
  const go = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    void navigate({ href: to });
  };
  return (
    <a href={to} onClick={go} aria-label={label}>
      {children}
    </a>
  );
}

export function RelatedLinks({ items, label }: { items: RagRelated[]; label: string }) {
  return (
    <ul className="rag-related" aria-label={label}>
      {items.map((r) => (
        <li key={`${r.out}/${r.collection}/${r.path}/${r.relation}`} className="type-body-medium">
          <span className="rag-muted">{r.out ? r.relation : `linked from, ${r.relation}`}</span>{" "}
          <Anchor to={addressOf(r)}>
            <Isolate>{r.foreign ? `${r.collection}/${r.path}` : r.path}</Isolate>
          </Anchor>
        </li>
      ))}
    </ul>
  );
}
