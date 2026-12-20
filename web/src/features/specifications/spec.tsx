import { useNavigate, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { useSpecDecisions, useSpecPage, useSpecTasks, useUpdateSpec } from "@/api";
import type { SpecDocRow, SpecPage, SpecStatus, SpecTaskStatus } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Anchor } from "@/features/rag/Related";
import { Button, Isolate, List, ListItem, Progress, useSnackbar } from "@/ui";
import { specHref } from "./board";
import { SpecGraph } from "./graph";
import { HistoryList } from "./history";
import { OutlineDoc } from "./outline";
import { Comments } from "./comments";
import { SpecFormDialog } from "./specform";
import { TaskDialog, TaskTreeDialog, taskHref } from "./tasks";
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

const DOC_TABS = [
  { value: "plan", label: "Plan" },
  { value: "impl_plan", label: "Implementation" },
  { value: "retro", label: "Retro" },
];

const BUILT_IN = DOC_TABS.map((t) => t.value);

const topicLabel = (d: SpecDocRow) => `${d.kind === "research" ? "Research" : d.kind}: ${d.topic}`;

export const sectionHref = (name: string, value: string) => `${specHref(name)}/s/${encodeURIComponent(value)}`;

export const specTabs = (page: SpecPage) => [
  { value: "overview", label: "Overview" },
  ...docTabs(page),
  { value: "graph", label: "Graph" },
  { value: "tasks", label: "Tasks" },
  { value: "decisions", label: "Decisions" },
  { value: "comments", label: "Comments" },
  { value: "history", label: "History" },
];

export function SpecSections({ name }: { name: string }) {
  const q = useSpecPage(name);
  const navigate = useNavigate();
  const { section } = useParams({ strict: false });
  const tab = section ?? "overview";
  return (
    <div className="list-pane">
      <PaneHeader title={name} />
      <QueryGate query={q} what="The specification did not load">
        {(p) => (
          <List kind="actions" label="Specification sections">
            {specTabs(p).map((t) => (
              <ListItem
                key={t.value}
                href={sectionHref(name, t.value)}
                selected={t.value === tab}
                onClick={(e) => {
                  e.preventDefault();
                  void navigate({ to: sectionHref(name, t.value) });
                }}
              >
                {t.label}
              </ListItem>
            ))}
          </List>
        )}
      </QueryGate>
    </div>
  );
}

const docTabs = (page: SpecPage) => [
  ...DOC_TABS,
  ...page.docs.filter((d) => !BUILT_IN.includes(d.kind)).map((d) => ({ value: `doc:${d.kind}:${d.topic}`, label: topicLabel(d) })),
];

export default function SpecRoute() {
  const { spec, section } = useParams({ strict: false });
  const q = useSpecPage(spec);
  return (
    <>
      <PaneHeader title={spec ?? "Specification"} subtitle={q.data ? `${q.data.spec.title}, ${STATUS_LABEL[q.data.spec.status]}` : undefined} />
      <QueryGate query={q} what="The specification did not load">
        {(p) => <SpecBody key={p.spec.name} page={p} tab={section ? decodeURIComponent(section) : "overview"} />}
      </QueryGate>
    </>
  );
}

function SpecBody({ page, tab }: { page: SpecPage; tab: string }) {
  const name = page.spec.name;
  const [, kind, topic] = tab.split(":");
  return (
    <div className="spc-detail">
      <div className="spc-panel">
        {tab === "overview" ? (
          <Overview page={page} />
        ) : tab === "graph" ? (
          <SpecGraph page={page} />
        ) : tab === "tasks" ? (
          <Tasks name={name} />
        ) : tab === "decisions" ? (
          <Decisions name={name} />
        ) : tab === "comments" ? (
          <Comments target={name} />
        ) : tab === "history" ? (
          <HistoryList spec={name} />
        ) : tab.startsWith("doc:") ? (
          <OutlineDoc key={tab} name={name} kind={kind!} topic={topic} />
        ) : (
          <OutlineDoc key={tab} name={name} kind={tab} />
        )}
      </div>
    </div>
  );
}

function Overview({ page }: { page: SpecPage }) {
  const { spec, approval } = page;
  const href = specHref(spec.name);
  const snackbar = useSnackbar();
  const update = useUpdateSpec();
  const [editing, setEditing] = useState(false);
  return (
    <div className="spc-overview" data-testid="spec-overview">
      <ol className="spc-steps type-label-large" aria-label="Lifecycle">
        {page.steps.map((s) => (
          <li key={s.status} aria-current={s.class === "now" ? "step" : undefined} className={s.class ? `spc-step spc-step--${s.class}` : "spc-step"}>
            {STATUS_LABEL[s.status]}
          </li>
        ))}
      </ol>
      <section aria-labelledby="spc-next-title">
        <h2 id="spc-next-title" className="type-title-small">
          Next step
        </h2>
        {spec.status === "review" && <Anchor to={`${href}/approvals`}>Review and approve</Anchor>}
        {page.actions.length === 0 ? (
          <p className="type-body-medium">{`No further moves from ${STATUS_LABEL[spec.status]}.`}</p>
        ) : (
          <div className="spc-actions" role="group" aria-label="Lifecycle actions">
            {page.actions.map((a) => (
              <Button
                key={a.status}
                variant={a.class === "primary" ? "filled" : "outlined"}
                disabled={update.isPending}
                onClick={() => update.mutate({ name: spec.name, patch: { status: a.status } }, { onError: (e) => snackbar.show({ message: e.message }) })}
              >
                {a.label}
              </Button>
            ))}
          </div>
        )}
        <Button variant="text" icon="edit" onClick={() => setEditing(true)}>
          Edit specification
        </Button>
        <SpecFormDialog open={editing} onClose={() => setEditing(false)} spec={spec} />
        {page.openDecisions > 0 && (
          <p className="type-body-medium">
            <Anchor to={`${href}/approvals`}>{`${page.openDecisions} open decisions`}</Anchor>
          </p>
        )}
      </section>
      <section aria-labelledby="spc-progress-title">
        <h2 id="spc-progress-title" className="type-title-small">
          Progress
        </h2>
        <p className="type-body-medium">{`${spec.progress.done} of ${spec.progress.total} tasks done, ${spec.progress.percent}%`}</p>
        <Progress value={spec.progress.percent} label="Progress" />
        <p className="type-body-small spc-muted">{Object.entries(page.byStatus).map(([k, n]) => `${k}: ${n}`).join(", ") || "No tasks"}</p>
      </section>
      <section aria-labelledby="spc-blockers-title">
        <h2 id="spc-blockers-title" className="type-title-small">
          Blockers
        </h2>
        {page.blockedBy.length === 0 ? <p className="type-body-medium spc-muted">None</p> : <ul className="spc-rows type-body-medium">{page.blockedBy.map((b) => <li key={b}>{b}</li>)}</ul>}
      </section>
      <section aria-labelledby="spc-approval-title">
        <h2 id="spc-approval-title" className="type-title-small">
          Approval
        </h2>
        <p className="type-body-medium">
          {approval ? `${approval.verdict === "approve" ? "Approved" : "Rejected"} by ${approval.by}${approval.note ? `, ${approval.note}` : ""}` : "No approval yet"}
        </p>
      </section>
      <section aria-labelledby="spc-docs-title">
        <h2 id="spc-docs-title" className="type-title-small">
          Documents
        </h2>
        <ul className="spc-rows type-body-medium">
          {page.docs.map((d) => (
            <li key={`${d.kind}/${d.topic}`}>
              <Anchor to={`${href}/docs/${encodeURIComponent(d.kind)}${d.topic ? `?topic=${encodeURIComponent(d.topic)}` : ""}`}>{d.topic ? `${d.kind} ${d.topic}` : d.kind}</Anchor>
              <span className="spc-muted">{d.version > 0 ? `, version ${d.version}` : ", not published"}</span>
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}

function Tasks({ name }: { name: string }) {
  const q = useSpecTasks({ spec: name });
  const [open, setOpen] = useState<"task" | "tree" | null>(null);
  return (
    <>
      <div className="spc-actions">
        <Button variant="tonal" icon="add" onClick={() => setOpen("task")}>
          New task
        </Button>
        <Button variant="outlined" onClick={() => setOpen("tree")}>
          Add task tree
        </Button>
      </div>
      {open === "task" && <TaskDialog spec={name} onClose={() => setOpen(null)} />}
      {open === "tree" && <TaskTreeDialog spec={name} onClose={() => setOpen(null)} />}
      <TaskList query={q} />
    </>
  );
}

function TaskList({ query: q }: { query: ReturnType<typeof useSpecTasks> }) {
  return (
    <QueryGate query={q} what="The tasks did not load">
      {(tasks) =>
        tasks.length === 0 ? (
          <p className="type-body-medium spc-muted">No tasks yet.</p>
        ) : (
          <div data-testid="spec-tasks">
            {TASK_ORDER.map(([status, label]) => {
              const rows = tasks.filter((t) => t.status === status);
              return rows.length === 0 ? null : (
                <section key={status} className="spc-group">
                  <h2 className="type-title-small">{label}</h2>
                  <ul className="spc-rows type-body-medium">
                    {rows.map((t) => (
                      <li key={t.id}>
                        <Anchor to={taskHref(t.id)}>
                          <Isolate>{t.title}</Isolate>
                        </Anchor>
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
          <p className="type-body-medium spc-muted">No decisions.</p>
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
