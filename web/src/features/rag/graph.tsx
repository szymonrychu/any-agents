import { useLocation, useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useState } from "react";
import { useRagCollections, useRagDocument, useRagGraph, useRagGraphStyle } from "@/api";
import type { RagGraph, RagMethod } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Markdown } from "@/features/agents/Markdown";
import { Button, Dialog, FilterChip, FilterChipSet, Graph, Isolate, SearchField, Select } from "@/ui";
import type { GraphEdge, GraphNode } from "@/ui";
import { addressOf, searchOf } from "./address";
import { Anchor, RelatedLinks } from "./Related";
import { METHODS } from "./search";

const LIMITS = ["50", "100", "200"];
const DEBOUNCE_MS = 300;
const PREVIEW_BYTES = 8192;

const previewOf = (lines: { text: string }[]): string => {
  const bytes = new TextEncoder().encode(lines.map((l) => l.text).join("\n"));
  return new TextDecoder().decode(bytes.slice(0, PREVIEW_BYTES)).replace(/\uFFFD$/, "");
};

export const graphNodes = (g: RagGraph): GraphNode[] =>
  g.nodes.map((n) => ({
    id: n.id,
    label: n.label,
    slot: n.slot,
    group: n.kind === "query" ? undefined : n.collection,
    query: n.kind === "query",
    data: { kind: n.kind, degree: n.degree },
  }));

export const graphEdges = (g: RagGraph): GraphEdge[] =>
  g.edges.map((e) => ({
    id: e.id,
    source: e.source,
    target: e.target,
    label: e.label,
    score: e.score || undefined,
    classes: e.kind === "similar" ? ["similar"] : [],
    data: { kind: e.kind, dashed: e.dashed },
  }));

function Preview({ collection, path }: { collection: string; path: string }) {
  const doc = useRagDocument(collection, path);
  return (
    <aside className="rag-preview" aria-label="Document preview" data-testid="rag-graph-preview">
      <QueryGate query={doc} what="The document did not load">
        {(d) => (
          <>
            <h2 className="type-title-small">
              <Isolate>{`${d.collection}/${d.path}`}</Isolate>
            </h2>
            <Markdown text={previewOf(d.lines)} />
            {Object.keys(d.meta).length > 0 && (
              <dl className="rag-facts type-body-medium">
                {Object.entries(d.meta).map(([k, v]) => (
                  <div key={k} className="rag-fact">
                    <dt>{k}</dt>
                    <dd>{v}</dd>
                  </div>
                ))}
              </dl>
            )}
            {d.out.length > 0 && <RelatedLinks items={d.out} label="This document links to" />}
            {d.in.length > 0 && <RelatedLinks items={d.in} label="Linked from" />}
            {d.similar.length > 0 && (
              <ul className="rag-related" aria-label="Similar documents">
                {d.similar.map((s) => (
                  <li key={`${s.collection}/${s.path}`} className="type-body-medium">
                    <Anchor to={addressOf(s)}>
                      <Isolate>{`${s.collection}/${s.path}`}</Isolate>
                    </Anchor>{" "}
                    <span className="rag-muted">{s.score.toFixed(2)}</span>
                  </li>
                ))}
              </ul>
            )}
            <Anchor to={addressOf(d)}>Open document</Anchor>
          </>
        )}
      </QueryGate>
    </aside>
  );
}

export function GraphPage() {
  const { pathname, searchStr } = useLocation();
  const navigate = useNavigate();
  const params = useMemo(() => new URLSearchParams(searchStr), [searchStr]);
  const q = params.get("q") ?? "";
  const collection = params.get("collection") ?? "";
  const limit = params.get("limit") ?? LIMITS[0]!;
  const methods = params.getAll("method").filter((m): m is RagMethod => METHODS.includes(m as RagMethod));
  const [text, setText] = useState(q);
  const [selected, setSelected] = useState<string | null>(null);
  const names = useRagCollections().data ?? [];
  const graph = useRagGraph({ collection: collection || undefined, limit: Number(limit), query: q, methods });
  const style = useRagGraphStyle();
  const nodes = useMemo(() => (graph.data ? graphNodes(graph.data) : []), [graph.data]);
  const edges = useMemo(() => (graph.data ? graphEdges(graph.data) : []), [graph.data]);
  const set = (next: { q?: string; collection?: string; limit?: string; methods?: RagMethod[] }) => {
    const m = next.methods ?? methods;
    void navigate({
      href: `${pathname}${searchOf([["q", (next.q ?? q).trim()], ["collection", next.collection ?? collection], ["limit", next.limit ?? limit], ...m.map((x): [string, string] => ["method", x])])}`,
      replace: true,
    });
  };
  useEffect(() => {
    if (text === q) return;
    const t = setTimeout(() => set({ q: text }), DEBOUNCE_MS);
    return () => clearTimeout(t);
  });
  const node = graph.data?.nodes.find((n) => n.id === selected && n.kind === "document");
  const toggleMethod = (m: RagMethod) => set({ methods: METHODS.filter((x) => (x === m ? !methods.includes(m) : methods.includes(x))) });
  return (
    <div className="rag-page">
      <div className="rag-filters">
        <SearchField label="Search the graph" value={text} onChange={setText} />
        {q.trim() !== "" && (
          <FilterChipSet label="Search methods">
            {METHODS.map((m) => (
              <FilterChip key={m} selected={methods.length === 0 || methods.includes(m)} onSelectedChange={() => toggleMethod(m)}>
                {m}
              </FilterChip>
            ))}
          </FilterChipSet>
        )}
        <Select label="Collection" value={collection} onChange={(v) => set({ collection: v })} options={[{ value: "", label: "All collections" }, ...names.map((c) => ({ value: c.name, label: c.name }))]} />
        {q.trim() === "" && <Select label="Documents" value={limit} onChange={(v) => set({ limit: v })} options={LIMITS.map((l) => ({ value: l, label: `Most linked ${l}` }))} />}
        {q.trim() !== "" && (
          <Button variant="text" onClick={() => setText("")}>
            Back to the map
          </Button>
        )}
      </div>
      <QueryGate query={graph} what="The graph did not load">
        {(g) =>
          g.nodes.length === 0 ? (
            <p className="type-body-medium rag-muted rag-pad">Nothing to draw.</p>
          ) : (
            <QueryGate query={style} what="The graph style did not load">
              {(s) => <Graph nodes={nodes} edges={edges} style={s} label={q ? "Search result graph" : "Document graph"} onSelect={setSelected} onOpen={(id) => {
                const n = g.nodes.find((x) => x.id === id);
                if (n && n.kind === "document") void navigate({ href: addressOf(n) });
              }} />}
            </QueryGate>
          )
        }
      </QueryGate>
      <Dialog open={node != null} onClose={() => setSelected(null)} title="Document preview"
        className="rag-preview-dialog"
        actions={
          <Button variant="text" onClick={() => setSelected(null)}>
            Close
          </Button>
        }
      >
        {node && <Preview collection={node.collection} path={node.path} />}
      </Dialog>
    </div>
  );
}
