import { useParams } from "@tanstack/react-router";
import { useState } from "react";
import { skillEntry, useCan, useSkillFile, useSkillText, useSkillView } from "@/api";
import type { SkillDetail, SkillView } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Markdown } from "@/features/agents/Markdown";
import { Anchor } from "@/features/rag/Related";
import { Button, Isolate, Tabs } from "@/ui";
import { AddToTemplate } from "./AddToTemplate";
import { EventList } from "./history";
import "./skills.css";

const TABS = [
  { value: "skill", label: "SKILL.md" },
  { value: "files", label: "Files" },
  { value: "versions", label: "Versions" },
  { value: "history", label: "History" },
  { value: "cards", label: "Cards" },
  { value: "changes", label: "Changes" },
  { value: "settings", label: "Settings" },
];

const skillHref = (name: string) => `/skills/${encodeURIComponent(name)}`;

export default function SkillPage() {
  const { name } = useParams({ strict: false });
  const q = useSkillText(name);
  if (q.data) return <SkillBody key={q.data.name} s={q.data} />;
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
  const view = useSkillView(s.name);
  const [tab, setTab] = useState("skill");
  const [placing, setPlacing] = useState(false);
  const entry = skillEntry(s);
  return (
    <>
      <PaneHeader
        title={s.name}
        actions={
          canTemplate &&
          entry && (
            <Button variant="tonal" icon="add" onClick={() => setPlacing(true)}>
              Add to template
            </Button>
          )
        }
      />
      <div className="skl-detail">
        <Tabs label="Skill sections" tabs={TABS} value={tab} onChange={setTab} />
        <div role="tabpanel" id={`panel-${tab}`} aria-labelledby={`tab-${tab}`} className="skl-panel">
          {tab === "skill" ? (
            <Overview s={s} view={view.data} />
          ) : tab === "files" ? (
            <Files s={s} />
          ) : tab === "versions" ? (
            <QueryGate query={view} what="The versions did not load">
              {(v) => <Versions name={s.name} view={v} />}
            </QueryGate>
          ) : tab === "history" ? (
            <QueryGate query={view} what="The history did not load">
              {(v) => <EventList events={v.history} />}
            </QueryGate>
          ) : null}
        </div>
      </div>
      {entry && <AddToTemplate entries={[entry]} open={placing} onClose={() => setPlacing(false)} />}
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
        <dd>{s.version}</dd>
        {view?.changed && (
          <>
            <dt>Draft</dt>
            <dd>The draft differs from the published version</dd>
          </>
        )}
        {view && <Mentions label="Mentions" names={view.mentionsOut} />}
        {view && <Mentions label="Mentioned by" names={view.mentionsIn} />}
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
      <div className="skl-capped" data-testid="skill-markdown">
        <Markdown text={s.markdown} />
      </div>
    </>
  );
}

function Files({ s }: { s: SkillDetail }) {
  const [path, setPath] = useState<string | null>(null);
  const file = useSkillFile(s.name, path);
  if (s.files.length === 0) return <p className="type-body-medium skl-muted">This skill has no files.</p>;
  return (
    <>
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
    </>
  );
}

function Versions({ name, view }: { name: string; view: SkillView }) {
  const [version, setVersion] = useState(0);
  const text = useSkillText(version ? name : undefined, version);
  return (
    <>
      <ul className="skl-rows type-body-medium" aria-label="Versions">
        {view.versions.map((v) => (
          <li key={v.version}>
            {`v${v.version}: ${v.note || "no note"}, ${v.by}, ${v.at}${v.override ? ", published over the check" : ""} `}
            <Button variant="text" onClick={() => setVersion(v.version)}>
              {`Open version ${v.version}`}
            </Button>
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
