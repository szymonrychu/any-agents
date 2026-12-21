import { useState } from "react";
import { useCan, useCreateProject, useDeleteProject, useProjectDetails, useUpdateProject } from "@/api";
import type { ProjectDetail, ProjectInput } from "@/api";
import { Page } from "@/app/Page";
import { QueryGate } from "@/app/LoadProblem";
import { Button, Checkbox, Dialog, Isolate, TextArea, TextField, useSnackbar } from "@/ui";
import "./settings.css";

const lines = (s: string) => s.split("\n").map((l) => l.trim()).filter(Boolean);
const short = (agent: string) => agent.slice(agent.indexOf("/") + 1);

export default function Projects() {
  const q = useProjectDetails();
  const canCreate = useCan("project_create");
  const canUpdate = useCan("project_update");
  const canDelete = useCan("project_delete");
  const [editing, setEditing] = useState<ProjectDetail | "new" | null>(null);
  const [deleting, setDeleting] = useState<ProjectDetail | null>(null);
  return (
    <Page title="Projects" subtitle="Declared in code, or created here" actions={canCreate ? <Button onClick={() => setEditing("new")}>New project</Button> : undefined}>
      <QueryGate query={q} what="The projects did not load" works="The rest of Settings still works.">
        {(projects) => (
          <>
            <div className="prj-list">
              {projects.map((p) => (
                <article key={p.id} className="prj" aria-label={p.title}>
                  <header className="prj__head">
                    <h2 className="type-title-medium">{p.title}</h2>
                    <code className="prj__id">{p.id}</code>
                    {p.managedBy === "helm" && <span className="prj__badge">Declared in code</span>}
                    {p.shadowed && <span className="prj__badge prj__badge--warn">Shadowed</span>}
                  </header>
                  {p.shadowed && <p className="type-body-small">A console project with this id is stored but inert, because the id is declared in code. Delete it to clear it.</p>}
                  <dl className="prj__facts">
                    <dt>Repositories</dt>
                    <dd>{p.github.length + p.gitlab.length ? [...p.github, ...p.gitlab].map((r) => <Isolate key={r}>{r}</Isolate>).flatMap((e, i) => (i ? [", ", e] : [e])) : "None"}</dd>
                    <dt>Agents</dt>
                    <dd>{p.agents.length ? p.agents.map((a) => (a.pinned ? `${short(a.name)} (pinned)` : short(a.name))).join(", ") : "None"}</dd>
                  </dl>
                  {(p.managedBy === "console" || p.shadowed) && (
                    <div className="prj__actions">
                      {p.managedBy === "console" && canUpdate && (
                        <Button variant="text" aria-label={`Edit ${p.title}`} onClick={() => setEditing(p)}>
                          Edit
                        </Button>
                      )}
                      {canDelete && (
                        <Button variant="text" aria-label={`Delete ${p.title}`} onClick={() => setDeleting(p)}>
                          Delete
                        </Button>
                      )}
                    </div>
                  )}
                </article>
              ))}
            </div>
            {editing && <ProjectDialog key={editing === "new" ? "new" : editing.id} project={editing === "new" ? null : editing} all={projects} onClose={() => setEditing(null)} />}
            {deleting && <DeleteDialog key={deleting.id} project={deleting} onClose={() => setDeleting(null)} />}
          </>
        )}
      </QueryGate>
    </Page>
  );
}

function ProjectDialog({ project, all, onClose }: { project: ProjectDetail | null; all: ProjectDetail[]; onClose: () => void }) {
  const create = useCreateProject();
  const update = useUpdateProject();
  const snackbar = useSnackbar();
  const [id, setId] = useState(project?.id ?? "");
  const [title, setTitle] = useState(project?.title ?? "");
  const [github, setGithub] = useState((project?.github ?? []).join("\n"));
  const [gitlab, setGitlab] = useState((project?.gitlab ?? []).join("\n"));
  const [agents, setAgents] = useState<string[]>(project?.agents.filter((a) => !a.pinned).map((a) => a.name) ?? []);
  const [createdId, setCreatedId] = useState<string | null>(null);
  const editing = project !== null || createdId !== null;
  const mutation = editing ? update : create;
  const pinned = new Map<string, string>();
  const names = new Set<string>();
  for (const p of all) {
    for (const a of p.agents) {
      names.add(a.name);
      if (a.pinned) pinned.set(a.name, p.title);
    }
  }
  const submit = () => {
    const input: ProjectInput = { id, title, github: lines(github), gitlab: lines(gitlab), agents };
    if (editing) {
      update.mutate({ ...input, id: project?.id ?? createdId! }, { onSuccess: onClose });
      return;
    }
    create.mutate(input, {
      onSuccess: () => {
        snackbar.show({ message: "Created. The other services pick it up in about a minute." });
        if (agents.length === 0) {
          onClose();
          return;
        }
        setCreatedId(id);
        update.mutate(input, { onSuccess: onClose });
      },
    });
  };
  return (
    <Dialog
      open
      onClose={onClose}
      title={project ? `Edit ${project.title}` : createdId ? `Edit ${title}` : "New project"}
      actions={
        <>
          <Button variant="text" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="text" disabled={mutation.isPending || !title.trim() || (!editing && !id)} onClick={submit}>
            {editing ? "Save" : "Create"}
          </Button>
        </>
      }
    >
      <div className="prj-form">
        {!editing && <TextField label="Id" value={id} onChange={(e) => setId(e.target.value)} helper="Lowercase letters, digits and hyphens. It cannot be changed later." />}
        <TextField label="Title" value={title} onChange={(e) => setTitle(e.target.value)} />
        <TextArea label="GitHub repositories" rows={3} value={github} onChange={(e) => setGithub(e.target.value)} helper="One owner/repo per line, exact." />
        <TextArea label="GitLab repositories" rows={3} value={gitlab} onChange={(e) => setGitlab(e.target.value)} helper="One group/path per line, exact." />
        <fieldset className="prj-form__agents">
          <legend className="type-label-large">Agents</legend>
          {[...names].sort().map((name) => {
            const home = pinned.get(name);
            return (
              <Checkbox
                key={name}
                label={home ? `${short(name)} (pinned to ${home})` : short(name)}
                checked={agents.includes(name)}
                disabled={home !== undefined}
                onChange={(on) => setAgents((l) => (on ? [...l, name] : l.filter((x) => x !== name)))}
              />
            );
          })}
        </fieldset>
        {mutation.error && <p className="field__error type-body-medium">{mutation.error.message}</p>}
      </div>
    </Dialog>
  );
}

function DeleteDialog({ project, onClose }: { project: ProjectDetail; onClose: () => void }) {
  const del = useDeleteProject();
  return (
    <Dialog
      open
      alert
      onClose={onClose}
      title={`Delete ${project.title}?`}
      actions={
        <>
          <Button variant="text" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="text" disabled={del.isPending} onClick={() => del.mutate({ id: project.id, title: "", github: [], gitlab: [], agents: [] }, { onSuccess: onClose })}>
            Delete
          </Button>
        </>
      }
    >
      <p className="type-body-medium">
        {project.shadowed ? "This removes only the stored console copy; the project declared in code stays." : "Its runs, sessions and the data in the other services stay. Creating a project with the same id attaches them again."}
      </p>
      {del.error && <p className="field__error type-body-medium">{del.error.message}</p>}
    </Dialog>
  );
}
