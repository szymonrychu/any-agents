import { useParams } from "@tanstack/react-router";
import { useState } from "react";
import { useApproveSpec, useDecideSpec, useSpecApprovals, useSpecDecisions, useSpecPage } from "@/api";
import type { SpecApproval, SpecDecision } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Anchor } from "@/features/rag/Related";
import { Button, Isolate, TextField } from "@/ui";
import { specHref } from "./board";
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

function Decide({ decision }: { decision: SpecDecision }) {
  const [note, setNote] = useState("");
  const decide = useDecideSpec();
  return (
    <li className="spc-decision">
      <p className="type-title-small">
        <Isolate>{decision.question}</Isolate>
      </p>
      <TextField label={`Note for decision ${decision.id}`} value={note} onChange={(e) => setNote(e.target.value)} />
      <div className="spc-actions">
        {decision.options.map((o, i) => (
          <Button key={o} variant={i === decision.recommended ? "filled" : "outlined"} onClick={() => decide.mutate({ id: decision.id, chosen: i, note: note.trim() })} disabled={decide.isPending}>
            {`Choose ${o}`}
          </Button>
        ))}
      </div>
      {decide.error && <p role="alert" className="type-body-medium">{decide.error.message}</p>}
    </li>
  );
}

const closedLine = (d: SpecDecision) => (d.state === "retired" ? "Replaced or withdrawn" : `Chosen: ${d.options[d.chosen] ?? d.chosen}${d.note ? `, ${d.note}` : ""}`);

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
            <Anchor to={specHref(p.spec.name)}>Back to the specification</Anchor>
            <section aria-labelledby="spc-docs-title">
              <h2 id="spc-docs-title" className="type-title-medium">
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
                    <h2 id="spc-open-title" className="type-title-medium">
                      Open decisions
                    </h2>
                    <ul className="spc-rows">
                      {list.filter((d) => d.state === "open").map((d) => (
                        <Decide key={d.id} decision={d} />
                      ))}
                    </ul>
                  </section>
                  <section aria-labelledby="spc-closed-title">
                    <h2 id="spc-closed-title" className="type-title-medium">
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
                  <h2 id="spc-history-title" className="type-title-medium">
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
