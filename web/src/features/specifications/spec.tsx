import { useParams } from "@tanstack/react-router";
import { useState } from "react";
import { useSpecPage, useSpecDecisions, useSpecDoc, useSpecTasks } from "@/api";
import type { SpecDocKind, SpecStatus, SpecTaskStatus } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Markdown } from "@/features/agents/Markdown";
import { Isolate, Tabs } from "@/ui";
import "./specifications.css";

export const STATUS_LABEL: Record<SpecStatus, string> = {
  draft: "Draft",
  review: "In review",
  approved: "Approved",
  in_progress: "In progress",
  done: "Done",
  archived: "Archived",
};

const TASK_ORDER: [SpecTaskStatus, string][] = [
  ["in_progress", "In progress"],
  ["review", "In review"],
  ["todo", "To do"],
  ["done", "Done"],
  ["dropped", "Dropped"],
];

const DOCS: { value: SpecDocKind; label: string }[] = [
  { value: "plan", label: "Plan" },
  { value: "impl_plan", label: "Implementation" },
  { value: "retro", label: "Retro" },
];

const TABS = [...DOCS, { value: "tasks", label: "Tasks" }, { value: "decisions", label: "Decisions" }];

export default function SpecPage() {
  const { spec } = useParams({ strict: false });
  const q = useSpecPage(spec);
  return (
    <>
      <PaneHeader title={spec ?? "Specification"} subtitle={q.data ? `${q.data.spec.title}, ${STATUS_LABEL[q.data.spec.status]}` : undefined} />
      <QueryGate query={q} what="The specification did not load">
        {(s) => <SpecBody key={s.spec.name} name={s.spec.name} />}
      </QueryGate>
    </>
  );
}

function SpecBody({ name }: { name: string }) {
  const [tab, setTab] = useState("plan");
  return (
    <div className="spc-detail">
      <Tabs label="Specification sections" tabs={TABS} value={tab} onChange={setTab} />
      <div role="tabpanel" id={`panel-${tab}`} aria-labelledby={`tab-${tab}`} className="spc-panel">
        {tab === "tasks" ? <Tasks name={name} /> : tab === "decisions" ? <Decisions name={name} /> : <Doc key={tab} name={name} kind={tab as SpecDocKind} />}
      </div>
    </div>
  );
}

function Doc({ name, kind }: { name: string; kind: SpecDocKind }) {
  const q = useSpecDoc(name, kind);
  return (
    <QueryGate query={q} what="The document did not load">
      {(body) => (body === null ? <p className="type-body-large spc-muted">Not written yet.</p> : <div data-testid="spec-doc"><Markdown text={body.body} /></div>)}
    </QueryGate>
  );
}

function Tasks({ name }: { name: string }) {
  const q = useSpecTasks({ spec: name });
  return (
    <QueryGate query={q} what="The tasks did not load">
      {(tasks) =>
        tasks.length === 0 ? (
          <p className="type-body-large spc-muted">No tasks yet.</p>
        ) : (
          <div data-testid="spec-tasks">
            {TASK_ORDER.map(([status, label]) => {
              const rows = tasks.filter((t) => t.status === status);
              return rows.length === 0 ? null : (
                <section key={status} className="spc-group">
                  <h2 className="type-title-medium">{label}</h2>
                  <ul className="spc-rows type-body-medium">
                    {rows.map((t) => (
                      <li key={t.id}>
                        <Isolate>{t.title}</Isolate>
                        {t.assignee && <span className="spc-muted">{`, ${t.assignee}`}</span>}
                        {t.blocked && <span className="spc-muted">, blocked</span>}
                      </li>
                    ))}
                  </ul>
                </section>
              );
            })}
          </div>
        )
      }
    </QueryGate>
  );
}

function Decisions({ name }: { name: string }) {
  const q = useSpecDecisions(name);
  return (
    <QueryGate query={q} what="The decisions did not load">
      {(list) =>
        list.length === 0 ? (
          <p className="type-body-large spc-muted">No decisions.</p>
        ) : (
          <ol className="spc-rows" data-testid="spec-decisions">
            {list.map((d) => (
              <li key={d.id} className="spc-decision">
                <p className="type-title-small">
                  <Isolate>{d.question}</Isolate>
                </p>
                <p className="type-body-small spc-muted">{d.state === "open" ? "Waiting for an answer" : d.state === "retired" ? "Replaced or withdrawn" : `Chosen: ${d.options[d.chosen] ?? d.chosen}`}</p>
                <ul className="type-body-medium">
                  {d.options.map((o, i) => (
                    <li key={o}>
                      <Isolate>{o}</Isolate>
                      {i === d.recommended && <span className="spc-muted">, recommended</span>}
                    </li>
                  ))}
                </ul>
              </li>
            ))}
          </ol>
        )
      }
    </QueryGate>
  );
}
