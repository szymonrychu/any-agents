import { useNavigate, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { useSpecs, useSpecTask, useSpecTasks } from "@/api";
import type { SpecLink, SpecTaskStatus } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Markdown } from "@/features/agents/Markdown";
import { Anchor } from "@/features/rag/Related";
import { Icon, Isolate, List, ListItem, Select, TextField } from "@/ui";
import { specHref } from "./board";
import "./specifications.css";

const ALL = "";
const STATUSES: SpecTaskStatus[] = ["todo", "in_progress", "review", "done", "dropped"];
const BLOCKED = [
  { value: ALL, label: "Any" },
  { value: "yes", label: "Blocked" },
  { value: "no", label: "Not blocked" },
];

export const taskHref = (id: number) => `/specifications/tasks/${id}`;

const refHref = (ref: string) => (ref.startsWith("T-") ? taskHref(Number(ref.slice(2))) : specHref(ref));

export function TasksPage() {
  const navigate = useNavigate();
  const [status, setStatus] = useState<SpecTaskStatus | typeof ALL>(ALL);
  const [blocked, setBlocked] = useState(ALL);
  const [spec, setSpec] = useState(ALL);
  const [assignee, setAssignee] = useState("");
  const [label, setLabel] = useState("");
  const specs = useSpecs().data ?? [];
  const query = useSpecTasks({
    status: status || undefined,
    blocked: blocked === "" ? undefined : blocked === "yes",
    spec: spec || undefined,
    assignee: assignee.trim() || undefined,
    label: label.trim() || undefined,
  });
  return (
    <div className="spc-page">
      <div className="spc-filters">
        <Select label="Status" value={status} onChange={(v) => setStatus(v as SpecTaskStatus | typeof ALL)} options={[{ value: ALL, label: "Any status" }, ...STATUSES.map((s) => ({ value: s, label: s }))]} />
        <Select label="Blocked" value={blocked} onChange={setBlocked} options={BLOCKED} />
        <Select label="Spec" value={spec} onChange={setSpec} options={[{ value: ALL, label: "Any spec" }, ...specs.map((s) => ({ value: s.name, label: s.name }))]} />
        <TextField label="Assignee" value={assignee} onChange={(e) => setAssignee(e.target.value)} />
        <TextField label="Task label" value={label} onChange={(e) => setLabel(e.target.value)} />
      </div>
      <QueryGate query={query} what="The tasks did not load">
        {(tasks) =>
          tasks.length === 0 ? (
            <p className="type-body-medium spc-muted spc-pad">No tasks match.</p>
          ) : (
            <List kind="actions" label="Tasks">
              {tasks.map((t) => {
                const to = taskHref(t.id);
                return (
                  <ListItem
                    key={t.id}
                    href={to}
                    leading={<Icon name="description" />}
                    overline={`T-${t.id}, ${t.status}${t.blocked ? ", blocked" : ""}`}
                    supporting={t.spec}
                    onClick={(e) => {
                      e.preventDefault();
                      void navigate({ to });
                    }}
                  >
                    <Isolate>{t.title}</Isolate>
                  </ListItem>
                );
              })}
            </List>
          )
        }
      </QueryGate>
    </div>
  );
}

function Links({ label, items }: { label: string; items: SpecLink[] }) {
  if (items.length === 0) return null;
  return (
    <section aria-label={label}>
      <h2 className="type-title-small">{label}</h2>
      <ul className="spc-rows type-body-medium" aria-label={label}>
        {items.map((l) => (
          <li key={l.ref}>
            <Anchor to={refHref(l.ref)}>{l.ref}</Anchor> <Isolate>{l.title}</Isolate>
            <span className="spc-muted">{`, ${l.status}`}</span>
          </li>
        ))}
      </ul>
    </section>
  );
}

export function TaskPage() {
  const { id } = useParams({ strict: false });
  const task = useSpecTask(Number(id));
  return (
    <>
      <PaneHeader title={`T-${id}`} subtitle={task.data?.title} />
      <QueryGate query={task} what="The task did not load">
        {(t) => (
          <div className="spc-detail" data-testid="spec-task">
            <p className="type-body-medium">
              {`${t.status}${t.assignee ? `, ${t.assignee}` : ""}${t.labels.length ? `, ${t.labels.join(", ")}` : ""}`}
              {" in "}
              <Anchor to={specHref(t.spec)}>{t.spec}</Anchor>
            </p>
            {t.body && <Markdown text={t.body} />}
            <Links label="Blocked by" items={t.blockedBy} />
            <Links label="Depends on" items={t.dependsOn} />
            <Links label="Required by" items={t.requiredBy} />
            <Links label="Part of" items={t.partOf} />
            <Links label="Children" items={t.children} />
          </div>
        )}
      </QueryGate>
    </>
  );
}
