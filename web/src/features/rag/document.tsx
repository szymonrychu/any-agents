import { useLocation, useParams } from "@tanstack/react-router";
import { useState } from "react";
import type { ReactNode } from "react";
import { useRagDocument } from "@/api";
import type { RagDocument } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Markdown } from "@/features/agents/Markdown";
import { Isolate, Switch } from "@/ui";
import { addressOf, searchOf } from "./address";
import { Anchor, RelatedLinks } from "./Related";
import "./rag.css";

function Facts({ rows, label, testid }: { rows: [string, ReactNode][]; label: string; testid?: string }) {
  return (
    <dl className="rag-facts type-body-medium" aria-label={label} data-testid={testid}>
      {rows.map(([k, v]) => (
        <div key={k} className="rag-fact">
          <dt>{k}</dt>
          <dd>{v}</dd>
        </div>
      ))}
    </dl>
  );
}

function Source({ d }: { d: RagDocument }) {
  const [rendered, setRendered] = useState(false);
  return (
    <section aria-labelledby="rag-source-title" data-testid="rag-document">
      <div className="rag-source-head">
        <h2 id="rag-source-title" className="type-title-medium">
          Source
        </h2>
        <Switch label="Rendered" checked={rendered} onChange={setRendered} />
      </div>
      {rendered ? (
        <Markdown text={d.lines.map((l) => l.text).join("\n")} />
      ) : (
        <ol className="rag-lines type-body-small">
          {d.lines.map((l) => (
            <li key={l.n} className="rag-line" value={l.n} data-hit={l.hit ? "true" : undefined} data-testid={l.hit ? "rag-line-hit" : undefined}>
              <code>{l.text}</code>
            </li>
          ))}
        </ol>
      )}
    </section>
  );
}

function Body({ d }: { d: RagDocument }) {
  const frontMatter = Object.entries(d.frontMatter).map(([k, v]): [string, ReactNode] => [k, typeof v === "string" ? v : JSON.stringify(v)]);
  const meta = Object.entries(d.meta).map(([k, v]): [string, ReactNode] => [
    k,
    <Anchor key={k} to={`/rag/meta${searchOf([["key", k], ["value", v]])}`}>
      {v}
    </Anchor>,
  ]);
  return (
    <div className="rag-detail">
      {d.chunk && (
        <blockquote className="rag-hit type-body-medium" data-testid="rag-hit">
          {d.chunk.heading && <strong>{d.chunk.heading}</strong>}
          <Isolate>{d.chunk.text}</Isolate>
        </blockquote>
      )}
      <Source d={d} />
      <Facts
        label="Details"
        testid="rag-details"
        rows={[
          ["Version", d.version],
          ["Size", `${d.sizeBytes} bytes`],
          ["Status", d.deleted ? `${d.status}, deleted` : d.status],
          ["Updated", d.updatedAt],
          ["Groups", d.readGroups.join(", ") || "none"],
        ]}
      />
      {frontMatter.length > 0 && <Facts label="Front matter" testid="rag-front-matter" rows={frontMatter} />}
      {meta.length > 0 && <Facts label="Meta" testid="rag-meta" rows={meta} />}
      <section aria-labelledby="rag-out-title" data-testid="rag-links">
        <h2 id="rag-out-title" className="type-title-medium">
          This document links to
        </h2>
        {d.out.length === 0 ? <p className="type-body-medium rag-muted">No links.</p> : <RelatedLinks items={d.out} label="This document links to" />}
        <h2 id="rag-in-title" className="type-title-medium">
          Linked from
        </h2>
        {d.in.length === 0 ? <p className="type-body-medium rag-muted">No links.</p> : <RelatedLinks items={d.in} label="Linked from" />}
      </section>
      {d.similar.length > 0 && (
        <section aria-labelledby="rag-similar-title">
          <h2 id="rag-similar-title" className="type-title-medium">
            Similar documents
          </h2>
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
        </section>
      )}
    </div>
  );
}

export default function RagDocumentPage() {
  const { collection, _splat } = useParams({ strict: false });
  const chunk = new URLSearchParams(useLocation().searchStr).get("chunk") ?? undefined;
  const doc = useRagDocument(collection, _splat, chunk);
  return (
    <>
      <PaneHeader title={_splat ?? "Document"} subtitle={collection} />
      <QueryGate query={doc} what="The document did not load">
        {(d) => <Body d={d} />}
      </QueryGate>
    </>
  );
}
