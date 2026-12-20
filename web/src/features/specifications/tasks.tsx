import { useLocation, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { useAddSpecEdge, useCreateSpecTask, useCreateSpecTaskTree, useRemoveSpecEdge, useSpecs, useSpecTask, useSpecTasks, useUpdateSpecTask } from "@/api";
import type { SpecEdge, SpecLink, SpecTaskDetail, SpecTaskNode, SpecTaskStatus } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { FilterChoice, FilterDialog, FilterTile } from "@/app/FilterTile";
import { PaneHeader } from "@/app/PaneHeader";
import { RailDivider, RailQuery } from "@/app/RailLane";
import { Markdown } from "@/features/agents/Markdown";
import { Anchor } from "@/features/rag/Related";
import { Button, Dialog, Isolate, MenuItem, RailTile, Select, TextArea, TextField, useSnackbar } from "@/ui";
import { specHref } from "./board";
import { Comments } from "./comments";
import "./specifications.css";

const ALL = "";
const STATUSES: SpecTaskStatus[] = ["todo", "in_progress", "review", "done", "dropped"];
const BLOCKED = [
  { value: ALL, label: "Blocked or not" },
  { value: "yes", label: "Blocked" },
  { value: "no", label: "Not blocked" },
];

export const taskHref = (id: number) => `/specifications/tasks/${id}`;

const refHref = (ref: string) => (ref.startsWith("T-") ? taskHref(Number(ref.slice(2))) : specHref(ref));

export function TasksLane() {
  const { pathname } = useLocation();
  const [status, setStatus] = useState<SpecTaskStatus | typeof ALL>(ALL);
  const [blocked, setBlocked] = useState(ALL);
  const [spec, setSpec] = useState(ALL);
  const [assignee, setAssignee] = useState("");
  const [label, setLabel] = useState("");
  const [asking, setAsking] = useState(false);
  const specs = useSpecs().data ?? [];
  const query = useSpecTasks({
    status: status || undefined,
    blocked: blocked === "" ? undefined : blocked === "yes",
    spec: spec || undefined,
    assignee: assignee.trim() || undefined,
    label: label.trim() || undefined,
  });
  const selected = pathname.startsWith("/specifications/tasks/") ? pathname.split("/")[3] : null;
  const count = [status, blocked, spec, assignee.trim(), label.trim()].filter(Boolean).length;
  return (
    <>
      <FilterTile count={count}>
        <FilterChoice on={status === ALL} onSelect={() => setStatus(ALL)}>
          Any status
        </FilterChoice>
        {STATUSES.map((s) => (
          <FilterChoice key={s} on={status === s} onSelect={() => setStatus(s)}>
            {s}
          </FilterChoice>
        ))}
        {BLOCKED.map((b) => (
          <FilterChoice key={b.value} on={blocked === b.value} onSelect={() => setBlocked(b.value)}>
            {b.label}
          </FilterChoice>
        ))}
        <FilterChoice on={spec === ALL} onSelect={() => setSpec(ALL)}>
          Any spec
        </FilterChoice>
        {specs.map((s) => (
          <FilterChoice key={s.name} on={spec === s.name} onSelect={() => setSpec(s.name)}>
            {s.name}
          </FilterChoice>
        ))}
        <MenuItem onSelect={() => setAsking(true)}>Assignee and label</MenuItem>
      </FilterTile>
      <RailDivider />
      <RailQuery query={query} what="tasks">
        {(tasks) => tasks.map((t) => <RailTile key={t.id} href={taskHref(t.id)} label={t.title} selected={String(t.id) === selected} />)}
      </RailQuery>
      <FilterDialog open={asking} title="Assignee and label" onClose={() => setAsking(false)}>
        <TextField label="Assignee" value={assignee} onChange={(e) => setAssignee(e.target.value)} />
        <TextField label="Task label" value={label} onChange={(e) => setLabel(e.target.value)} />
      </FilterDialog>
    </>
  );
}

function Links({ label, items, onRemove }: { label: string; items: SpecLink[]; onRemove?: (ref: string) => void }) {
  if (items.length === 0) return null;
  return (
    <section aria-label={label}>
      <h2 className="type-title-small">{label}</h2>
      <ul className="spc-rows type-body-medium" aria-label={label}>
        {items.map((l) => (
          <li key={l.ref}>
            <Anchor to={refHref(l.ref)}>{l.ref}</Anchor> <Isolate>{l.title}</Isolate>
            <span className="spc-muted">{`, ${l.status}`}</span>
            {onRemove && (
              <Button variant="text" size="small" aria-label={`Remove ${l.ref}`} onClick={() => onRemove(l.ref)}>
                Remove
              </Button>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}

const labelsOf = (text: string) =>
  text
    .split(",")
    .map((l) => l.trim())
    .filter(Boolean);

export function TaskDialog({ spec, task, onClose }: { spec: string; task?: SpecTaskDetail; onClose: () => void }) {
  const snackbar = useSnackbar();
  const create = useCreateSpecTask();
  const update = useUpdateSpecTask(task?.id ?? 0);
  const [title, setTitle] = useState(task?.title ?? "");
  const [body, setBody] = useState(task?.body ?? "");
  const [assignee, setAssignee] = useState(task?.assignee ?? "");
  const [labels, setLabels] = useState(task?.labels.join(", ") ?? "");
  const fail = (e: Error) => snackbar.show({ message: e.message });
  const submit = () =>
    task
      ? update.mutate({ title: title.trim(), body, assignee: assignee.trim(), labels: labelsOf(labels) }, { onSuccess: onClose, onError: fail })
      : create.mutate({ spec, title: title.trim(), body, assignee: assignee.trim(), labels: labelsOf(labels), partOf: 0 }, { onSuccess: onClose, onError: fail });
  const pending = create.isPending || update.isPending;
  return (
    <Dialog
      open
      onClose={onClose}
      title={task ? `Edit T-${task.id}` : "New task"}
      actions={
        <>
          <Button variant="text" onClick={onClose} disabled={pending}>
            Cancel
          </Button>
          <Button variant="filled" onClick={submit} disabled={pending || title.trim() === ""}>
            Save task
          </Button>
        </>
      }
    >
      <div className="spc-form">
        <TextField label="Task title" value={title} onChange={(e) => setTitle(e.target.value)} />
        <TextArea label="Task body" value={body} onChange={(e) => setBody(e.target.value)} />
        <TextField label="Task assignee" value={assignee} onChange={(e) => setAssignee(e.target.value)} />
        <TextField label="Task labels" helper="Separated by commas." value={labels} onChange={(e) => setLabels(e.target.value)} />
      </div>
    </Dialog>
  );
}

const treeOf = (text: string): SpecTaskNode[] => {
  const roots: SpecTaskNode[] = [];
  const path: SpecTaskNode[] = [];
  for (const line of text.split("\n")) {
    const title = line.trim();
    if (!title) continue;
    const depth = Math.min(Math.floor((line.length - line.trimStart().length) / 2), path.length);
    const node: SpecTaskNode = { title, children: [] };
    (depth === 0 ? roots : path[depth - 1]!.children).push(node);
    path.length = depth;
    path.push(node);
  }
  return roots;
};

export function TaskTreeDialog({ spec, onClose }: { spec: string; onClose: () => void }) {
  const snackbar = useSnackbar();
  const create = useCreateSpecTaskTree(spec);
  const [text, setText] = useState("");
  const nodes = treeOf(text);
  return (
    <Dialog
      open
      onClose={onClose}
      title="Add task tree"
      actions={
        <>
          <Button variant="text" onClick={onClose} disabled={create.isPending}>
            Cancel
          </Button>
          <Button variant="filled" onClick={() => create.mutate(nodes, { onSuccess: onClose, onError: (e) => snackbar.show({ message: e.message }) })} disabled={create.isPending || nodes.length === 0}>
            Create tasks
          </Button>
        </>
      }
    >
      <TextArea label="Tasks" helper="One task per line. Indent a line by two spaces to make it a subtask of the line above." rows={8} value={text} onChange={(e) => setText(e.target.value)} />
    </Dialog>
  );
}

const RELATIONS = [
  { value: "depends_on", label: "Depends on" },
  { value: "part_of", label: "Part of" },
];

function Edges({ task }: { task: SpecTaskDetail }) {
  const snackbar = useSnackbar();
  const add = useAddSpecEdge();
  const remove = useRemoveSpecEdge();
  const [relation, setRelation] = useState<SpecEdge["relation"]>("depends_on");
  const [to, setTo] = useState("");
  const from = `T-${task.id}`;
  const fail = (e: Error) => snackbar.show({ message: e.message });
  return (
    <>
      <Links label="Blocked by" items={task.blockedBy} onRemove={(ref) => remove.mutate({ from, relation: "depends_on", to: ref }, { onError: fail })} />
      <Links label="Depends on" items={task.dependsOn} onRemove={(ref) => remove.mutate({ from, relation: "depends_on", to: ref }, { onError: fail })} />
      <Links label="Required by" items={task.requiredBy} />
      <Links label="Part of" items={task.partOf} onRemove={(ref) => remove.mutate({ from, relation: "part_of", to: ref }, { onError: fail })} />
      <Links label="Children" items={task.children} />
      <section aria-label="Add edge" className="spc-form">
        <Select label="Relation" value={relation} onChange={(v) => setRelation(v as SpecEdge["relation"])} options={RELATIONS} />
        <TextField label="Target ref" helper="A task such as T-4, or a specification such as S-2." value={to} onChange={(e) => setTo(e.target.value)} />
        <div className="spc-actions">
          <Button
            disabled={add.isPending || to.trim() === ""}
            onClick={() => add.mutate({ from, relation, to: to.trim() }, { onSuccess: () => setTo(""), onError: fail })}
          >
            Add edge
          </Button>
        </div>
      </section>
    </>
  );
}

function TaskBody({ t }: { t: SpecTaskDetail }) {
  const snackbar = useSnackbar();
  const update = useUpdateSpecTask(t.id);
  const [editing, setEditing] = useState(false);
  return (
    <div className="spc-detail" data-testid="spec-task">
      <p className="type-body-medium">
        {`${t.status}${t.assignee ? `, ${t.assignee}` : ""}${t.labels.length ? `, ${t.labels.join(", ")}` : ""}`}
        {" in "}
        <Anchor to={specHref(t.spec)}>{t.spec}</Anchor>
      </p>
      {t.body && <Markdown text={t.body} />}
      <div className="spc-actions">
        <Button variant="outlined" icon="edit" onClick={() => setEditing(true)}>
          Edit task
        </Button>
      </div>
      {editing && <TaskDialog spec={t.spec} task={t} onClose={() => setEditing(false)} />}
      <Select
        label="Task status"
        value={t.status}
        onChange={(v) => update.mutate({ status: v as SpecTaskStatus }, { onError: (e) => snackbar.show({ message: e.message }) })}
        options={STATUSES.map((s) => ({ value: s, label: s }))}
      />
      <Edges task={t} />
      <Comments target={`T-${t.id}`} />
    </div>
  );
}

export function TaskPage() {
  const { id } = useParams({ strict: false });
  const task = useSpecTask(Number(id));
  return (
    <>
      <PaneHeader title={`T-${id}`} subtitle={task.data?.title} />
      <QueryGate query={task} what="The task did not load">
        {(t) => <TaskBody t={t} />}
      </QueryGate>
    </>
  );
}
