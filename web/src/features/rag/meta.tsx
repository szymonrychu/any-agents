import { useLocation, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useRagMeta, useRagMetaFields } from "@/api";
import type { RagMetaScope } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Button, FilterChip, FilterChipSet, Isolate, TextField } from "@/ui";
import { addressOf, searchOf } from "./address";
import { Anchor } from "./Related";
import "./rag.css";

export function MetaPage() {
  const { pathname, searchStr } = useLocation();
  const navigate = useNavigate();
  const params = new URLSearchParams(searchStr);
  const scope: RagMetaScope = params.get("scope") === "internal" ? "internal" : "meta";
  const key = params.get("key") ?? "";
  const value = params.get("value") ?? "";
  const [keyText, setKeyText] = useState(key);
  const [valueText, setValueText] = useState(value);
  const [cursors, setCursors] = useState<string[]>([]);
  const fields = useRagMetaFields();
  const cursor = cursors[cursors.length - 1];
  const found = useRagMeta({ scope, key, value: value || undefined, cursor });
  const go = (next: { scope?: RagMetaScope; key?: string; value?: string }) => {
    setCursors([]);
    void navigate({ href: `${pathname}${searchOf([["scope", (next.scope ?? scope) === "internal" ? "internal" : undefined], ["key", next.key ?? key], ["value", next.value ?? value]])}` });
  };
  return (
    <div className="rag-page">
      <div className="rag-filters">
        <FilterChipSet label="Meta scope">
          <FilterChip selected={scope === "meta"} onSelectedChange={() => go({ scope: "meta" })}>
            meta
          </FilterChip>
          <FilterChip selected={scope === "internal"} onSelectedChange={() => go({ scope: "internal" })}>
            internal
          </FilterChip>
        </FilterChipSet>
        {(fields.data ?? []).length > 0 && (
          <FilterChipSet label="Defined keys">
            {(fields.data ?? []).map((f) => (
              <FilterChip
                key={f.name}
                selected={key === f.name}
                onSelectedChange={() => {
                  setKeyText(f.name);
                  go({ key: f.name });
                }}
              >
                {f.name}
              </FilterChip>
            ))}
          </FilterChipSet>
        )}
        <TextField label="Key" value={keyText} onChange={(e) => setKeyText(e.target.value)} />
        <TextField label="Value" value={valueText} onChange={(e) => setValueText(e.target.value)} />
        <div>
          <Button variant="tonal" onClick={() => go({ key: keyText.trim(), value: valueText.trim() })}>
            Find documents
          </Button>
        </div>
      </div>
      {key === "" ? (
        <p className="type-body-medium rag-muted rag-pad">Pick a key to list the documents that hold it.</p>
      ) : (
        <QueryGate query={found} what="The documents did not load">
          {(page) => (
            <div className="rag-pad" data-testid="rag-meta-results">
              {page.documents.length === 0 ? (
                <p className="type-body-medium rag-muted">No document holds that.</p>
              ) : (
                <ul className="rag-related" aria-label="Documents">
                  {page.documents.map((d) => (
                    <li key={`${d.collection}/${d.path}`} className="type-body-medium">
                      <Anchor to={addressOf(d)}>
                        <Isolate>{`${d.collection}/${d.path}`}</Isolate>
                      </Anchor>
                    </li>
                  ))}
                </ul>
              )}
              <div className="rag-pager">
                <Button variant="text" disabled={cursors.length === 0} onClick={() => setCursors(cursors.slice(0, -1))}>
                  Previous
                </Button>
                <Button variant="text" disabled={page.nextCursor === ""} onClick={() => setCursors([...cursors, page.nextCursor])}>
                  Next
                </Button>
              </div>
            </div>
          )}
        </QueryGate>
      )}
    </div>
  );
}
