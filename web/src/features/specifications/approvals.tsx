import { useParams } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import type { MouseEvent } from "react";
import { canRepick, useApproveSpec, useSpecApprovals, useSpecDecisions, useSpecPage } from "@/api";
import type { SpecApproval, SpecDecision } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { atLeast, useBreakpoint } from "@/app/breakpoints";
import { PaneHeader } from "@/app/PaneHeader";
import { Button, Isolate, TextField } from "@/ui";
import { STATUS_LABEL } from "./spec";
import { DecisionGraph, DecisionTree, DecisionWizard, decisionAnchor, hashDecision, spendHash } from "./tree";
import "./specifications.css";

const verdictLine = (a: SpecApproval) => `${a.verdict === "approve" ? "Approved" : "Rejected"} by ${a.by}${a.note ? `, ${a.note}` : ""}`;

/** Point the page at a decision of the tree: the tree reacts to the hash change, also when the hash is already that. */
function linkToDecision(e: MouseEvent<HTMLAnchorElement>, id: number) {
  if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || e.button !== 0) return;
  e.preventDefault();
  window.history.replaceState(window.history.state, "", `#${decisionAnchor(id)}`);
  window.dispatchEvent(new HashChangeEvent("hashchange"));
}

function Verdict({ name, open, loading, failed }: { name: string; open: SpecDecision[]; loading: boolean; failed: boolean }) {
  const [note, setNote] = useState("");
  const approve = useApproveSpec(name);
  // open decisions turn Approve off; while they load it waits, and if they cannot be loaded the server refusal is the guard
  const blocked = approve.isPending || loading || open.length > 0;
  const send = (verdict: SpecApproval["verdict"]) => approve.mutate({ verdict, note: note.trim() }, { onSuccess: () => setNote("") });
  return (
    <section aria-label="Decision" className="spc-form">
      {open.length > 0 && (
        <div>
          <p id="spc-open-why" className="type-body-medium">Answer these decisions before approving</p>
          <ul id="spc-open-list" className="spc-rows type-body-medium" aria-labelledby="spc-open-why">
            {open.map((d) => (
              <li key={d.id}>
                <a href={`#${decisionAnchor(d.id)}`} onClick={(e) => linkToDecision(e, d.id)}>
                  {`Decision ${d.id}: `}
                  <Isolate>{d.question}</Isolate>
                </a>
              </li>
            ))}
          </ul>
        </div>
      )}
      <TextField label="Note" value={note} onChange={(e) => setNote(e.target.value)} />
      <div className="spc-actions">
        <Button
          onClick={() => !blocked && send("approve")}
          disabled={blocked}
          disabledInteractive={open.length > 0}
          aria-describedby={open.length > 0 ? "spc-open-why spc-open-list" : undefined}
        >
          Approve
        </Button>
        <Button variant="outlined" onClick={() => send("reject")} disabled={approve.isPending || note.trim() === ""}>
          Reject
        </Button>
      </div>
      {failed && <p role="alert" className="type-body-medium">The decisions could not be loaded; any-sdd still refuses approval while one is open.</p>}
      {approve.error && <p role="alert" className="type-body-medium">{approve.error.message}</p>}
    </section>
  );
}

type View = "tree" | "graph" | "wizard";

export default function ApprovalsPage() {
  const { spec } = useParams({ strict: false });
  const bp = useBreakpoint();
  const [picked, setPicked] = useState<View | null>(null);
  const [focusId, setFocusId] = useState<number>();
  const wide = atLeast(bp, "large");
  const view: View = picked === "graph" && !wide ? "tree" : (picked ?? (bp === "compact" ? "wizard" : "tree"));
  // a view or decision the user picks ends any decision link still waiting for its decision
  const show = (v: View, id?: number) => {
    spendHash();
    setPicked(v);
    setFocusId(id);
  };
  const page = useSpecPage(spec);
  const approvals = useSpecApprovals(spec);
  const decisions = useSpecDecisions(spec);
  // a link to a decision of the list brings the tree back when the page shows the steps or the graph
  useEffect(() => {
    const list = decisions.data;
    if (!list) return;
    const onHash = () => {
      if (hashDecision(list)) setPicked("tree");
    };
    onHash();
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, [decisions.data]);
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
            {p.spec.status === "review" && <Verdict name={p.spec.name} open={(decisions.data ?? []).filter((d) => d.state === "open")} loading={decisions.isPending} failed={decisions.isError} />}
            <QueryGate query={decisions} what="The decisions did not load">
              {(list) => (
                <>
                  <section aria-labelledby="spc-open-title">
                    <h2 id="spc-open-title" className="type-title-small">
                      {`Decisions, ${list.filter((d) => d.state === "open").length} open`}
                    </h2>
                    {view !== "wizard" && (
                      <div className="spc-actions">
                        <Button variant={view === "tree" ? "filled" : "outlined"} onClick={() => show("tree")}>
                          Tree
                        </Button>
                        {wide && (
                          <Button variant={view === "graph" ? "filled" : "outlined"} onClick={() => show("graph")}>
                            Graph
                          </Button>
                        )}
                        <Button variant="outlined" onClick={() => show("wizard")}>
                          Step through
                        </Button>
                      </div>
                    )}
                    {view === "wizard" ? (
                      <DecisionWizard list={list} onTree={(id) => show("tree", id)} />
                    ) : view === "graph" ? (
                      <DecisionGraph list={list} onOpen={(id) => show("tree", id)} />
                    ) : (
                      <DecisionTree list={list} editable={canRepick(p.spec.status)} focusId={focusId} />
                    )}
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
