import { Outlet, useLocation, useNavigate, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { mountable, skillEntry, useCan, useSkillText, useSkillCategories, useSkills, useSkillView } from "@/api";
import type { SkillDetail } from "@/api";
import { ListDetail } from "@/app/ListDetail";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { isBelow } from "@/app/useChildSelected";
import { TenantPicker } from "../tenants/TenantPicker";
import { Button, Icon, Isolate, List, ListItem, SearchField, Select } from "@/ui";
import { AddToTemplate } from "./AddToTemplate";
import { ImportDialog } from "./ImportDialog";
import "./skills.css";

const BASE = "/skills";
const ALL = "";

export default function Skills() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const canTemplate = useCan("resource_apply");
  const [category, setCategory] = useState(ALL);
  const [q, setQ] = useState("");
  const [importing, setImporting] = useState(false);
  const [placing, setPlacing] = useState(false);
  const categories = useSkillCategories().data ?? [];
  const query = useSkills({ category: category || undefined, q: q.trim() || undefined });
  const selected = isBelow(pathname, BASE) ? decodeURIComponent(pathname.slice(BASE.length + 1).split("/")[0] ?? "") : null;
  const batch = (query.data ?? []).flatMap((s) => skillEntry(s) ?? []);
  return (
    <>
      <ListDetail
        hasSelection={selected !== null}
        backTo={BASE}
        listLabel="Skills list"
        placeholder={<p className="type-body-large">Pick a skill to read it, see its versions and where it came from.</p>}
        detail={<Outlet />}
        list={
          <div className="list-pane">
            <PaneHeader
              title="Skills"
              actions={
                <>
                  <TenantPicker service="skills" />
                  {canTemplate && (
                    <Button variant="tonal" icon="add" aria-label="Import skills" onClick={() => setImporting(true)}>
                      Import
                    </Button>
                  )}
                </>
              }
            />
            <div className="skl-filters">
              <SearchField label="Search skills" value={q} onChange={setQ} />
              <Select label="Category" value={category} onChange={setCategory} options={[{ value: ALL, label: "All categories" }, ...categories.map((c) => ({ value: c.name, label: `${c.name} (${c.skills})` }))]} />
              {canTemplate && category && !q.trim() && (
                <div>
                  <Button variant="text" icon="add" disabled={batch.length === 0} onClick={() => setPlacing(true)}>
                    Add category to template
                  </Button>
                </div>
              )}
            </div>
            <QueryGate query={query} what="The skills did not load">
              {(skills) =>
                skills.length === 0 ? (
                  <p className="type-body-large skl-muted skl-detail">No skills here. Import some from a GitHub repository.</p>
                ) : (
                  <List kind="actions" label="Skills">
                    {skills.map((s) => {
                      const to = `${BASE}/${encodeURIComponent(s.name)}`;
                      return (
                        <ListItem
                          key={s.name}
                          href={to}
                          selected={s.name === selected}
                          leading={<Icon name="description" />}
                          supporting={mountable(s) ? s.category : `${s.category}, written in any-skills`}
                          onClick={(e) => {
                            e.preventDefault();
                            void navigate({ to });
                          }}
                        >
                          <Isolate>{s.name}</Isolate>
                        </ListItem>
                      );
                    })}
                  </List>
                )
              }
            </QueryGate>
          </div>
        }
      />
      <ImportDialog canTemplate={canTemplate} open={importing} onClose={() => setImporting(false)} />
      <AddToTemplate entries={batch} open={placing} onClose={() => setPlacing(false)} />
    </>
  );
}

export function SkillPage() {
  const { name } = useParams({ strict: false });
  const q = useSkillText(name);
  if (q.data) return <SkillBody key={q.data.name} s={q.data} />;
  return (
    <>
      <PaneHeader title="Skill" />
      <QueryGate query={q} what="The skill did not load">
        {() => null}
      </QueryGate>
    </>
  );
}

function SkillBody({ s }: { s: SkillDetail }) {
  const canTemplate = useCan("resource_apply");
  const versions = useSkillView(s.name);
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
        <p className="type-body-large">
          <Isolate>{s.description}</Isolate>
        </p>
        <dl className="skl-facts type-body-medium">
          <dt>Category</dt>
          <dd>{s.category}</dd>
          <dt>Version</dt>
          <dd>{s.version}</dd>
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
        <section aria-labelledby="skl-text">
          <h2 id="skl-text" className="type-title-medium">
            SKILL.md
          </h2>
          <pre className="skl-md type-body-small" data-testid="skill-markdown">
            {s.markdown}
          </pre>
        </section>
        <section aria-labelledby="skl-versions">
          <h2 id="skl-versions" className="type-title-medium">
            Versions
          </h2>
          {versions.isError && <p className="type-body-medium">Could not load the versions. {versions.error.message}</p>}
          <ul className="type-body-medium" data-testid="skill-versions">
            {(versions.data?.versions ?? []).map((v) => (
              <li key={v.version}>
                v{v.version}: {v.note || "no note"} ({v.by})
              </li>
            ))}
          </ul>
        </section>
      </div>
      {entry && <AddToTemplate entries={[entry]} open={placing} onClose={() => setPlacing(false)} />}
    </>
  );
}
