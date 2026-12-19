import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useRagCollections, useRagSearch } from "@/api";
import { ListDetail } from "@/app/ListDetail";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { isBelow } from "@/app/useChildSelected";
import { FilterChip, FilterChipSet, Icon, Isolate, List, ListItem, SearchField } from "@/ui";
import { TenantPicker } from "../tenants/TenantPicker";
import { addressOf } from "./document";
import "./rag.css";

const BASE = "/rag";
const LIMIT = 20;

export default function Rag() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  const [collections, setCollections] = useState<string[]>([]);
  const names = useRagCollections().data ?? [];
  const search = useRagSearch({ query: q, collections, limit: LIMIT });
  const toggle = (name: string) => setCollections((c) => (c.includes(name) ? c.filter((x) => x !== name) : [...c, name]));
  return (
    <ListDetail
      hasSelection={isBelow(pathname, BASE)}
      backTo={BASE}
      listLabel="Documents list"
      placeholder={<p className="type-body-large">Search the shared documents, then open a hit to read it and follow its links.</p>}
      detail={<Outlet />}
      list={
        <div className="list-pane">
          <PaneHeader title="RAG" actions={<TenantPicker service="rag" />} />
          <div className="rag-filters">
            <SearchField label="Search documents" value={q} onChange={setQ} />
            {names.length > 0 && (
              <FilterChipSet label="Collections">
                {names.map((c) => (
                  <FilterChip key={c.name} selected={collections.includes(c.name)} onSelectedChange={() => toggle(c.name)}>
                    {c.name}
                  </FilterChip>
                ))}
              </FilterChipSet>
            )}
          </div>
          {q.trim() === "" ? (
            <p className="type-body-large rag-muted rag-pad">Type a question to search the documents.</p>
          ) : (
            <QueryGate query={search} what="The search did not run">
              {(hits) =>
                hits.length === 0 ? (
                  <p className="type-body-large rag-muted rag-pad">Nothing matches that.</p>
                ) : (
                  <List kind="actions" label="Hits">
                    {hits.map((h) => {
                      const to = `${addressOf(h)}?chunk=${encodeURIComponent(h.chunk.id)}`;
                      return (
                        <ListItem
                          key={h.chunk.id}
                          href={to}
                          leading={<Icon name="description" />}
                          supporting={h.snippet}
                          onClick={(e) => {
                            e.preventDefault();
                            void navigate({ href: to });
                          }}
                        >
                          <Isolate>{`${h.collection}/${h.path}`}</Isolate>
                        </ListItem>
                      );
                    })}
                  </List>
                )
              }
            </QueryGate>
          )}
        </div>
      }
    />
  );
}
