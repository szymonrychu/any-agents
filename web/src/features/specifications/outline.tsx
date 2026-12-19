import { useLocation, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { useSpecDoc, useSpecOutline, useSpecPage } from "@/api";
import type { SpecCard, SpecDocKind } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Markdown } from "@/features/agents/Markdown";
import { Anchor } from "@/features/rag/Related";
import { Isolate, Select } from "@/ui";
import { specHref } from "./board";
import "./specifications.css";

function Cards({ cards }: { cards: SpecCard[] }) {
  return (
    <ul className="spc-cardtree">
      {cards.map((c) => (
        <li key={c.id} className="spc-cardnode">
          <h3 className="type-title-small">
            <Isolate>{c.title}</Isolate>
          </h3>
          {c.body && <Markdown text={c.body} />}
          {c.children.length > 0 && <Cards cards={c.children} />}
        </li>
      ))}
    </ul>
  );
}

function Document({ name, kind, topic }: { name: string; kind: SpecDocKind; topic: string }) {
  const page = useSpecPage(name);
  const [picked, setPicked] = useState(0);
  const doc = useSpecDoc(name, kind, picked);
  const list = page.data?.documents.find((g) => g.kind === kind && g.topic === topic)?.versions ?? [];
  const current = picked || list[0]?.version || 0;
  return (
    <section aria-label="Document" className="spc-doc">
      {list.length > 0 && (
        <Select
          label="Version"
          value={String(current)}
          onChange={(v) => setPicked(Number(v))}
          options={list.map((v, i) => ({ value: String(v.version), label: `Version ${v.version}${i === 0 ? " (latest)" : ""}` }))}
        />
      )}
      <QueryGate query={doc} what="The document did not load">
        {(d) => (d === null ? <p className="type-body-medium spc-muted">Not written yet.</p> : <div data-testid="spec-doc"><Markdown text={d.body} /></div>)}
      </QueryGate>
    </section>
  );
}

export function OutlineDoc({ name, kind, topic = "" }: { name: string; kind: SpecDocKind; topic?: string }) {
  const outline = useSpecOutline(name, kind, topic);
  return (
    <div className="spc-panel">
      <QueryGate query={outline} what="The outline did not load">
        {(cards) => (cards.length === 0 ? <p className="type-body-medium spc-muted">No cards yet.</p> : <div data-testid="spec-outline"><Cards cards={cards} /></div>)}
      </QueryGate>
      <Document name={name} kind={kind} topic={topic} />
    </div>
  );
}

export default function DocPage() {
  const { spec, kind } = useParams({ strict: false });
  const { searchStr } = useLocation();
  const topic = new URLSearchParams(searchStr).get("topic") ?? "";
  return (
    <>
      <PaneHeader title={`${kind ?? "Document"}${topic ? ` ${topic}` : ""}`} subtitle={spec} />
      <div className="spc-detail">
        {spec && <Anchor to={specHref(spec)}>Back to the specification</Anchor>}
        {spec && kind && <OutlineDoc key={`${kind}/${topic}`} name={spec} kind={kind} topic={topic} />}
      </div>
    </>
  );
}
