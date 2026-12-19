import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import { useRagCollections, useRagSearch } from "@/api";
import type { RagHit, RagMethod, RagVia } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Button, FilterChip, FilterChipSet, Isolate, SearchField } from "@/ui";
import { useNavigate } from "@tanstack/react-router";
import { addressOf, searchOf } from "./address";
import { Anchor, RelatedLinks } from "./Related";

export const METHODS: RagMethod[] = ["vector", "lexical", "graph"];
const LIMIT = 20;
const DEBOUNCE_MS = 300;

export const viaText = (v: RagVia): string => v.methods.join(", ") + (v.seed ? `: ${v.relation} from ${v.seed}` : "");

export function Highlighted({ text, spans }: { text: string; spans: { start: number; end: number }[] }): ReactNode {
  const parts: ReactNode[] = [];
  let at = 0;
  for (const s of spans) {
    if (s.start > at) parts.push(text.slice(at, s.start));
    parts.push(<mark key={s.start}>{text.slice(s.start, s.end)}</mark>);
    at = s.end;
  }
  parts.push(text.slice(at));
  return <>{parts}</>;
}

function HitRow({ hit }: { hit: RagHit }) {
  const [more, setMore] = useState(false);
  const to = `${addressOf(hit)}${searchOf([["chunk", hit.chunkId]])}`;
  return (
    <li className="rag-hit-row" data-testid="rag-search-hit">
      <h3 className="type-title-small">
        <Anchor to={to}>
          <Isolate>{`${hit.collection}/${hit.path}`}</Isolate>
        </Anchor>
      </h3>
      {hit.heading && <p className="type-label-medium rag-muted">{hit.heading}</p>}
      <p className="type-label-medium rag-muted">{`Score ${hit.score.toFixed(2)}, via ${viaText(hit.via)}`}</p>
      <p className="type-body-medium rag-snippet">
        <Highlighted text={hit.snippet} spans={hit.highlights} />
      </p>
      {hit.related.length > 0 && <RelatedLinks items={hit.related} label="Related documents" />}
      {hit.more.length > 0 && (
        <>
          {more && <RelatedLinks items={hit.more} label="More related documents" />}
          <Button variant="text" onClick={() => setMore(!more)}>
            {more ? "Fewer" : `${hit.more.length} more`}
          </Button>
        </>
      )}
    </li>
  );
}

export function SearchPage() {
  const navigate = useNavigate();
  const [text, setText] = useState("");
  const [q, setQ] = useState("");
  const [collections, setCollections] = useState<string[]>([]);
  const [methods, setMethods] = useState<RagMethod[]>(METHODS);
  const names = useRagCollections().data ?? [];
  const search = useRagSearch({ query: q, collections, methods, limit: LIMIT });
  useEffect(() => {
    const t = setTimeout(() => setQ(text), DEBOUNCE_MS);
    return () => clearTimeout(t);
  }, [text]);
  const toggleCollection = (name: string) => setCollections((c) => (c.includes(name) ? c.filter((x) => x !== name) : [...c, name]));
  const toggleMethod = (m: RagMethod) => setMethods((cur) => (cur.includes(m) ? cur.filter((x) => x !== m) : METHODS.filter((x) => x === m || cur.includes(x))));
  const graphHref = `/rag/graph${searchOf([["q", q.trim()], ...methods.map((m): [string, string] => ["method", m]), ...collections.slice(0, 1).map((c): [string, string] => ["collection", c])])}`;
  return (
    <div className="rag-page">
      <div className="rag-filters">
        <SearchField label="Search documents" value={text} onChange={setText} />
        <FilterChipSet label="Search methods">
          {METHODS.map((m) => (
            <FilterChip key={m} selected={methods.includes(m)} onSelectedChange={() => toggleMethod(m)}>
              {m}
            </FilterChip>
          ))}
        </FilterChipSet>
        {names.length > 0 && (
          <FilterChipSet label="Collections">
            {names.map((c) => (
              <FilterChip key={c.name} selected={collections.includes(c.name)} onSelectedChange={() => toggleCollection(c.name)}>
                {c.name}
              </FilterChip>
            ))}
          </FilterChipSet>
        )}
      </div>
      {q.trim() === "" ? (
        <p className="type-body-medium rag-muted rag-pad">Type a question to search the documents.</p>
      ) : (
        <QueryGate query={search} what="The search did not run">
          {(hits) =>
            hits.length === 0 ? (
              <p className="type-body-medium rag-muted rag-pad">Nothing matches that.</p>
            ) : (
              <>
                <div className="rag-pad">
                  <Button variant="outlined" onClick={() => void navigate({ href: graphHref })}>
                    Show as graph
                  </Button>
                </div>
                <ul className="rag-hits" aria-label="Hits">
                  {hits.map((h) => (
                    <HitRow key={h.chunkId} hit={h} />
                  ))}
                </ul>
              </>
            )
          }
        </QueryGate>
      )}
    </div>
  );
}
