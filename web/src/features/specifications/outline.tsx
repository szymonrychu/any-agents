import { useLocation, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { usePutSpecDoc, useSpecDoc, useSpecOutline, useSpecPage } from "@/api";
import type { SpecCard, SpecDocKind } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Markdown } from "@/features/agents/Markdown";
import { Anchor } from "@/features/rag/Related";
import { PromptField } from "@/features/triggers/PromptField";
import { Button, Isolate, Select, TextField, useSnackbar } from "@/ui";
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

function DocEditor({ name, kind, topic, body, onDone }: { name: string; kind: SpecDocKind; topic: string; body: string; onDone: () => void }) {
  const snackbar = useSnackbar();
  const put = usePutSpecDoc(name);
  const [text, setText] = useState(body);
  const [note, setNote] = useState("");
  return (
    <div className="spc-form">
      <PromptField label="Markdown" value={text} onChange={setText} variables={[]} variablesHelp="Raw markdown of the document. Saving writes the next version." />
      <TextField label="Version note" value={note} onChange={(e) => setNote(e.target.value)} />
      <div className="spc-actions">
        <Button
          disabled={put.isPending || text.trim() === ""}
          onClick={() => put.mutate({ kind, topic, body: text, note: note.trim() }, { onSuccess: onDone, onError: (e) => snackbar.show({ message: e.message }) })}
        >
          Save version
        </Button>
        <Button variant="text" onClick={onDone} disabled={put.isPending}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

function Document({ name, kind, topic }: { name: string; kind: SpecDocKind; topic: string }) {
  const page = useSpecPage(name);
  const [picked, setPicked] = useState(0);
  const [editing, setEditing] = useState(false);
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
        {(d) =>
          editing ? (
            <DocEditor
              name={name}
              kind={kind}
              topic={topic}
              body={d?.body ?? ""}
              onDone={() => {
                setPicked(0);
                setEditing(false);
              }}
            />
          ) : (
            <>
              {d === null ? <p className="type-body-large spc-muted">Not written yet.</p> : <div data-testid="spec-doc"><Markdown text={d.body} /></div>}
              <div className="spc-actions">
                <Button variant="outlined" icon="edit" onClick={() => setEditing(true)}>
                  Edit document
                </Button>
              </div>
            </>
          )
        }
      </QueryGate>
    </section>
  );
}

export function OutlineDoc({ name, kind, topic = "" }: { name: string; kind: SpecDocKind; topic?: string }) {
  const outline = useSpecOutline(name, kind, topic);
  return (
    <div className="spc-panel">
      <QueryGate query={outline} what="The outline did not load">
        {(cards) => (cards.length === 0 ? <p className="type-body-large spc-muted">No cards yet.</p> : <div data-testid="spec-outline"><Cards cards={cards} /></div>)}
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
