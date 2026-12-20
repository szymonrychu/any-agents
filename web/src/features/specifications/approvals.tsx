import { useParams } from "@tanstack/react-router";
import { useLayoutEffect, useRef, useState } from "react";
import { useApproveSpec, useDecideSpec, useSpecApprovals, useSpecDecisions, useSpecPage } from "@/api";
import type { ComponentProps } from "react";
import type { SpecApproval, SpecDecision } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Button, Dialog, Isolate, TextArea, TextField } from "@/ui";
import { STATUS_LABEL } from "./spec";
import "./specifications.css";

const verdictLine = (a: SpecApproval) => `${a.verdict === "approve" ? "Approved" : "Rejected"} by ${a.by}${a.note ? `, ${a.note}` : ""}`;

function Verdict({ name }: { name: string }) {
  const [note, setNote] = useState("");
  const approve = useApproveSpec(name);
  const send = (verdict: SpecApproval["verdict"]) => approve.mutate({ verdict, note: note.trim() }, { onSuccess: () => setNote("") });
  return (
    <section aria-label="Decision" className="spc-form">
      <TextField label="Note" value={note} onChange={(e) => setNote(e.target.value)} />
      <div className="spc-actions">
        <Button onClick={() => send("approve")} disabled={approve.isPending}>
          Approve
        </Button>
        <Button variant="outlined" onClick={() => send("reject")} disabled={approve.isPending || note.trim() === ""}>
          Reject
        </Button>
      </div>
      {approve.error && <p role="alert" className="type-body-medium">{approve.error.message}</p>}
    </section>
  );
}

const nativeGrow = typeof CSS !== "undefined" && CSS.supports("field-sizing", "content");

function GrowingNote({ value, ...rest }: Omit<ComponentProps<typeof TextArea>, "ref">) {
  const ref = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (nativeGrow || !el) return;
    el.style.height = "auto";
    el.style.height = `${el.scrollHeight}px`;
  }, [value]);
  return <TextArea ref={ref} value={value} {...rest} />;
}

export function Decide({ decision }: { decision: SpecDecision }) {
  const [note, setNote] = useState("");
  const [other, setOther] = useState("");
  const [asking, setAsking] = useState(false);
  const [ask, setAsk] = useState("");
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState("");
  const decide = useDecideSpec();
  const expand = () => {
    setDraft(note);
    setEditing(true);
  };
  const done = () => {
    setNote(draft);
    setEditing(false);
  };
  return (
    <li className="spc-decision">
      <p className="type-title-small">
        <Isolate>{decision.question}</Isolate>
      </p>
      {decision.infoRequest && (
        <p className="type-body-medium">
          <span className="spc-badge">More info asked</span> <Isolate>{decision.infoRequest}</Isolate>
        </p>
      )}
      <GrowingNote className="spc-note" label={`Note for decision ${decision.id}`} value={note} maxLength={8000} onChange={(e) => setNote(e.target.value)} />
      <div className="spc-actions">
        <Button variant="text" onClick={expand}>
          Expand
        </Button>
      </div>
      <div className="spc-actions">
        {decision.options.map((o, i) => (
          <Button key={o} variant={i === decision.recommended ? "filled" : "outlined"} onClick={() => decide.mutate({ id: decision.id, chosen: i, note: note.trim() })} disabled={decide.isPending}>
            {`Choose ${o}`}
          </Button>
        ))}
      </div>
      <div className="spc-actions">
        <TextField label={`Other answer for decision ${decision.id}`} value={other} maxLength={2000} onChange={(e) => setOther(e.target.value)} />
        <Button variant="outlined" onClick={() => decide.mutate({ id: decision.id, answer: other.trim(), note: note.trim() })} disabled={decide.isPending || other.trim() === ""}>
          Answer
        </Button>
      </div>
      <div className="spc-actions">
        {asking ? (
          <>
            <GrowingNote className="spc-note" label="What do you need to know?" value={ask} maxLength={2000} onChange={(e) => setAsk(e.target.value)} />
            <Button onClick={() => decide.mutate({ id: decision.id, ask: ask.trim() })} disabled={decide.isPending || ask.trim() === ""}>
              Send
            </Button>
          </>
        ) : (
          <Button variant="text" onClick={() => setAsking(true)}>
            Ask for more info
          </Button>
        )}
      </div>
      <Dialog
        open={editing}
        onClose={() => setEditing(false)}
        title="Edit note"
        actions={
          <>
            <Button variant="text" onClick={() => setEditing(false)}>
              Cancel
            </Button>
            <Button variant="text" onClick={done}>
              Done
            </Button>
          </>
        }
      >
        <TextArea className="spc-note-editor" label="Note editor" rows={14} value={draft} maxLength={8000} onChange={(e) => setDraft(e.target.value)} />
      </Dialog>
      {decide.error && <p role="alert" className="type-body-medium">{decide.error.message}</p>}
    </li>
  );
}

const closedLine = (d: SpecDecision) =>
  d.state === "retired" ? "Replaced or withdrawn" : `${d.answer ? `Answered: ${d.answer}` : `Chosen: ${d.options[d.chosen] ?? d.chosen}`}${d.note ? `, ${d.note}` : ""}`;

export default function ApprovalsPage() {
  const { spec } = useParams({ strict: false });
  const page = useSpecPage(spec);
  const approvals = useSpecApprovals(spec);
  const decisions = useSpecDecisions(spec);
  return (
    <>
      <PaneHeader title="Approvals" subtitle={page.data ? `${spec}, ${STATUS_LABEL[page.data.spec.status]}` : spec} />
      <QueryGate query={page} what="The specification did not load">
        {(p) => (
          <div className="spc-detail" data-testid="spec-approvals">
            <section aria-labelledby="spc-docs-title">
              <h2 id="spc-docs-title" className="type-title-small">
                Documents under review
              </h2>
              <ul className="spc-rows type-body-medium">
                {p.docs.filter((d) => d.version > 0).map((d) => (
                  <li key={`${d.kind}/${d.topic}`}>{`${d.kind}${d.topic ? ` ${d.topic}` : ""}, version ${d.version}${d.note ? `, ${d.note}` : ""}`}</li>
                ))}
              </ul>
            </section>
            {p.spec.status === "review" && <Verdict name={p.spec.name} />}
            <QueryGate query={decisions} what="The decisions did not load">
              {(list) => (
                <>
                  <section aria-labelledby="spc-open-title">
                    <h2 id="spc-open-title" className="type-title-small">
                      Open decisions
                    </h2>
                    <ul className="spc-rows">
                      {list.filter((d) => d.state === "open").map((d) => (
                        <Decide key={d.id} decision={d} />
                      ))}
                    </ul>
                  </section>
                  <section aria-labelledby="spc-closed-title">
                    <h2 id="spc-closed-title" className="type-title-small">
                      Closed decisions
                    </h2>
                    <ul className="spc-rows type-body-medium">
                      {list.filter((d) => d.state !== "open").map((d) => (
                        <li key={d.id}>
                          <Isolate>{d.question}</Isolate>
                          <span className="spc-muted">{`, ${closedLine(d)}`}</span>
                        </li>
                      ))}
                    </ul>
                  </section>
                </>
              )}
            </QueryGate>
            <QueryGate query={approvals} what="The approvals did not load">
              {(list) => (
                <section aria-labelledby="spc-history-title">
                  <h2 id="spc-history-title" className="type-title-small">
                    Approval history
                  </h2>
                  <ul className="spc-rows type-body-medium">
                    {list.map((a) => (
                      <li key={a.id}>{`${verdictLine(a)} on ${a.at}`}</li>
                    ))}
                  </ul>
                </section>
              )}
            </QueryGate>
          </div>
        )}
      </QueryGate>
    </>
  );
}
