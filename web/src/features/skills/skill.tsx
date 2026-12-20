import { useNavigate, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { mountable, useCan, useDeleteSkill, useRestoreSkillVersion, useSkillCategories, useSkillDraft, useSkillFile, useSkillsRoles, useSkillText, useSkillTools, useSkillView, useUpdateSkill } from "@/api";
import type { SkillDetail, SkillDraft, SkillView } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Markdown } from "@/features/agents/Markdown";
import { Anchor } from "@/features/rag/Related";
import { ConfirmDelete } from "@/features/rag/collections";
import { Button, Isolate, Select, TextField, useSnackbar } from "@/ui";
import { AddToTemplate } from "./AddToTemplate";
import { CardsTab } from "./cards";
import { ChangesTab } from "./changes";
import { DraftFiles } from "./files";
import { EventList } from "./history";
import "./skills.css";

export const READ_TABS = [
  { value: "skill", label: "SKILL.md" },
  { value: "files", label: "Files" },
  { value: "versions", label: "Versions" },
  { value: "history", label: "History" },
];

export const WRITE_TABS = [
  { value: "cards", label: "Cards" },
  { value: "changes", label: "Changes" },
  { value: "settings", label: "Settings" },
];

const unpublishedOf = (v: SkillView): SkillDetail => ({ name: v.name, description: v.description, category: v.category, version: 0, manualOnly: false, publishedAt: "", publishedBy: "", source: null, markdown: "", files: [] });

function download(name: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: "text/markdown" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = `${name}-SKILL.md`;
  link.click();
  URL.revokeObjectURL(url);
}

export const skillHref = (name: string) => `/skills/${encodeURIComponent(name)}`;

export default function SkillPage() {
  const { name } = useParams({ strict: false });
  const q = useSkillText(name);
  const view = useSkillView(name);
  if (q.data) return <SkillBody key={q.data.name} s={q.data} />;
  if (view.data?.version === 0) return <SkillBody key={view.data.name} s={unpublishedOf(view.data)} />;
  return (
    <>
      {!q.isPending && <PaneHeader title="Skill" />}
      <QueryGate query={q} what="The skill did not load">
        {() => null}
      </QueryGate>
    </>
  );
}

function SkillBody({ s }: { s: SkillDetail }) {
  const canTemplate = useCan("resource_apply");
  const { write } = useSkillsRoles();
  const view = useSkillView(s.name);
  const tab = useParams({ strict: false }).tab ?? "skill";
  const [placing, setPlacing] = useState(false);
  const attachable = mountable(s);
  return (
    <>
      <PaneHeader
        title={s.name}
        actions={
          canTemplate &&
          attachable && (
            <Button variant="tonal" icon="add" onClick={() => setPlacing(true)}>
              Add to template
            </Button>
          )
        }
      />
      <div className="skl-detail">
        <div className="skl-panel">
          {tab === "skill" ? (
            <Overview s={s} view={view.data} />
          ) : tab === "files" ? (
            <Files s={s} write={write} />
          ) : tab === "versions" ? (
            <QueryGate query={view} what="The versions did not load">
              {(v) => <Versions name={s.name} view={v} write={write} />}
            </QueryGate>
          ) : tab === "history" ? (
            <QueryGate query={view} what="The history did not load">
              {(v) => <EventList events={v.history} />}
            </QueryGate>
          ) : !write ? null : tab === "cards" ? (
            <CardsTab name={s.name} />
          ) : tab === "changes" ? (
            <ChangesTab name={s.name} />
          ) : tab === "settings" ? (
            <QueryGate query={view} what="The settings did not load">
              {(v) => <Settings name={s.name} view={v} />}
            </QueryGate>
          ) : null}
        </div>
      </div>
      {attachable && <AddToTemplate names={[s.name]} open={placing} onClose={() => setPlacing(false)} />}
    </>
  );
}

function Mentions({ label, names }: { label: string; names: string[] }) {
  return (
    <>
      <dt>{label}</dt>
      <dd>
        {names.length === 0
          ? "None"
          : names.map((n, i) => (
              <span key={n}>
                {i > 0 && ", "}
                <Anchor to={skillHref(n)}>{n}</Anchor>
              </span>
            ))}
      </dd>
    </>
  );
}

export function UsesTools({ name }: { name: string }) {
  const used = (useSkillTools().data ?? []).filter((t) => t.usedBy.includes(name));
  return (
    <>
      <dt>Uses tools</dt>
      <dd>
        {used.length === 0
          ? "None"
          : used.map((t, i) => (
              <span key={t.id}>
                {i > 0 && ", "}
                <Isolate>{`${t.server}/${t.name}`}</Isolate>
                {t.gone && <span className="skl-muted"> gone</span>}
              </span>
            ))}
      </dd>
    </>
  );
}

function Overview({ s, view }: { s: SkillDetail; view?: SkillView }) {
  return (
    <>
      <p className="type-body-medium">
        <Isolate>{s.description}</Isolate>
      </p>
      <dl className="skl-facts type-body-medium">
        <dt>Category</dt>
        <dd>{s.category}</dd>
        <dt>Version</dt>
        <dd>{s.version > 0 ? s.version : "Not published yet"}</dd>
        {view?.changed && (
          <>
            <dt>Draft</dt>
            <dd>The draft differs from the published version</dd>
          </>
        )}
        {view && <Mentions label="Mentions" names={view.mentionsOut} />}
        {view && <Mentions label="Mentioned by" names={view.mentionsIn} />}
        {view && <UsesTools name={s.name} />}
        {s.source ? (
          <>
            <dt>Repository</dt>
            <dd>
              <a href={s.source.url} target="_blank" rel="noreferrer">
                {s.source.repo}
              </a>
            </dd>
            <dt>Path</dt>
            <dd>{s.source.path}</dd>
            <dt>Ref</dt>
            <dd>{s.source.version}</dd>
            <dt>Commit</dt>
            <dd className="skl-mono">{s.source.sha}</dd>
            {s.source.modified && (
              <>
                <dt>Edited</dt>
                <dd>Changed in any-skills since the import</dd>
              </>
            )}
          </>
        ) : (
          <>
            <dt>Source</dt>
            <dd>Written in any-skills. It has no GitHub source, so it cannot be added to a template.</dd>
          </>
        )}
      </dl>
      {s.version > 0 && (
        <div>
          <Button variant="text" icon="download" onClick={() => download(s.name, s.markdown)}>
            Download SKILL.md
          </Button>
        </div>
      )}
      <div className="skl-capped" data-testid="skill-markdown">
        <Markdown text={s.markdown} />
      </div>
    </>
  );
}

function Files({ s, write }: { s: SkillDetail; write: boolean }) {
  const [path, setPath] = useState<string | null>(null);
  const file = useSkillFile(s.name, path);
  return (
    <>
      {s.files.length === 0 && <p className="type-body-medium skl-muted">This skill has no files.</p>}
      <ul className="skl-rows type-body-medium" aria-label="Files">
        {s.files.map((f) => (
          <li key={f.path}>
            <Button variant="text" onClick={() => setPath(f.path)}>
              {f.path}
            </Button>{" "}
            <span className="skl-muted">{`${f.size} bytes`}</span>
          </li>
        ))}
      </ul>
      {path !== null && (
        <QueryGate query={file} what="The file did not load">
          {(text) => (
            <pre className="skl-capped type-body-small" data-testid="skill-file">
              {text}
            </pre>
          )}
        </QueryGate>
      )}
      {write && <DraftFiles name={s.name} />}
    </>
  );
}

function Versions({ name, view, write }: { name: string; view: SkillView; write: boolean }) {
  const snackbar = useSnackbar();
  const [version, setVersion] = useState(0);
  const text = useSkillText(version ? name : undefined, version);
  const draft = useSkillDraft(name, write);
  const restore = useRestoreSkillVersion(name);
  return (
    <>
      <ul className="skl-rows type-body-medium" aria-label="Versions">
        {view.versions.map((v) => (
          <li key={v.version}>
            {`v${v.version}: ${v.note || "no note"}, ${v.by}, ${v.at}${v.override ? ", published over the check" : ""} `}
            <Button variant="text" onClick={() => setVersion(v.version)}>
              {`Open version ${v.version}`}
            </Button>
            {write && (
              <Button
                variant="text"
                disabled={!draft.data || restore.isPending}
                onClick={() => draft.data && restore.mutate({ version: v.version, draftRev: draft.data.draftRev }, { onSuccess: () => snackbar.show({ message: `Version ${v.version} is the draft now` }), onError: (e) => snackbar.show({ message: e.message }) })}
              >
                {`Restore version ${v.version}`}
              </Button>
            )}
          </li>
        ))}
      </ul>
      {version > 0 && (
        <QueryGate query={text} what="The version did not load">
          {(d) => (
            <div data-testid="skill-version">
              <Markdown text={d.markdown} />
            </div>
          )}
        </QueryGate>
      )}
    </>
  );
}

function Settings({ name, view }: { name: string; view: SkillView }) {
  const draft = useSkillDraft(name);
  return (
    <QueryGate query={draft} what="The settings did not load">
      {(d) => <SettingsForm name={name} view={view} draft={d} />}
    </QueryGate>
  );
}

function SettingsForm({ name, view, draft }: { name: string; view: SkillView; draft: SkillDraft }) {
  const snackbar = useSnackbar();
  const navigate = useNavigate();
  const update = useUpdateSkill(name);
  const remove = useDeleteSkill();
  const categories = useSkillCategories().data ?? [];
  const [description, setDescription] = useState(view.description);
  const [trigger, setTrigger] = useState(view.trigger);
  const [category, setCategory] = useState(view.category);
  const [asking, setAsking] = useState(false);
  const names = categories.some((c) => c.name === category) ? categories.map((c) => c.name) : [category, ...categories.map((c) => c.name)];
  return (
    <div className="skl-form">
      <TextField label="Description" value={description} onChange={(e) => setDescription(e.target.value)} />
      <TextField label="Trigger" helper="When an agent should load the skill. Leave empty to use the start of the description." value={trigger} onChange={(e) => setTrigger(e.target.value)} />
      <Select label="Category" value={category} onChange={setCategory} options={names.map((n) => ({ value: n, label: n }))} />
      <div className="skl-actions">
        <Button
          variant="filled"
          disabled={update.isPending || description.trim() === ""}
          onClick={() => update.mutate({ rev: draft.rev, description: description.trim(), trigger: trigger.trim(), category }, { onSuccess: () => snackbar.show({ message: "Settings saved" }), onError: (e) => snackbar.show({ message: e.message }) })}
        >
          Save settings
        </Button>
        <Button variant="outlined" icon="delete" onClick={() => setAsking(true)}>
          Delete skill
        </Button>
      </div>
      <ConfirmDelete
        open={asking}
        title={`Delete ${name}?`}
        pending={remove.isPending}
        onClose={() => setAsking(false)}
        onConfirm={() =>
          remove.mutate(
            { name, rev: draft.rev },
            {
              onSuccess: () => void navigate({ to: "/skills/list" }),
              onError: (e) => {
                setAsking(false);
                snackbar.show({ message: e.message });
              },
            },
          )
        }
      >
        <p>The skill leaves the list. An admin can bring it back from Deleted.</p>
      </ConfirmDelete>
    </div>
  );
}
