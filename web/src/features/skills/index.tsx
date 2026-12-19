import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useState } from "react";
import { mountable, skillEntry, useCan, useLatestPublishes, useSkillCategories, useSkills, useSkillsRoles } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { RailStack } from "@/app/RailStack";
import type { RailLevel } from "@/app/RailStack";
import { Button, Icon, Isolate, List, ListItem, SearchField, Select, Tabs } from "@/ui";
import { TenantPicker } from "../tenants/TenantPicker";
import { AddToTemplate } from "./AddToTemplate";
import { DeletedPage } from "./deleted";
import { GraphPage } from "./graph";
import { HistoryPage } from "./history";
import { ImportDialog } from "./ImportDialog";
import "./skills.css";

const BASE = "/skills";
const ALL = "";

function HomePage() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const canTemplate = useCan("resource_apply");
  const [category, setCategory] = useState(ALL);
  const [q, setQ] = useState("");
  const [placing, setPlacing] = useState(false);
  const categories = useSkillCategories().data ?? [];
  const latest = useLatestPublishes().data ?? [];
  const query = useSkills({ category: category || undefined, q: q.trim() || undefined });
  const selected = pathname.startsWith(`${BASE}/`) ? decodeURIComponent(pathname.slice(BASE.length + 1).split("/")[0] ?? "") : null;
  const batch = (query.data ?? []).flatMap((s) => skillEntry(s) ?? []);
  return (
    <>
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
      {latest.length > 0 && (
        <section className="skl-latest" aria-labelledby="skl-latest-title">
          <h2 id="skl-latest-title" className="type-title-small">
            Latest publishes
          </h2>
          <ol className="skl-rows type-body-medium" aria-label="Latest publishes">
            {latest.map((s) => (
              <li key={s.name}>
                <Isolate>{s.name}</Isolate> <span className="skl-muted">{`v${s.version} by ${s.publishedBy}, ${s.publishedAt}`}</span>
              </li>
            ))}
          </ol>
        </section>
      )}
      <QueryGate query={query} what="The skills did not load">
        {(skills) =>
          skills.length === 0 ? (
            <p className="type-body-large skl-muted skl-pad">No skills here. Import some from a GitHub repository.</p>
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
      <AddToTemplate entries={batch} open={placing} onClose={() => setPlacing(false)} />
    </>
  );
}

interface Section {
  value: string;
  label: string;
  to: string;
  admin?: boolean;
  page: () => ReactNode;
}

const SECTIONS: Section[] = [
  { value: "skills", label: "Skills", to: BASE, page: () => <HomePage /> },
  { value: "graph", label: "Graph", to: `${BASE}/graph`, page: () => <GraphPage /> },
  { value: "history", label: "History", to: `${BASE}/history`, page: () => <HistoryPage /> },
  { value: "deleted", label: "Deleted", to: `${BASE}/deleted`, admin: true, page: () => <DeletedPage /> },
];

export default function Skills() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const canTemplate = useCan("resource_apply");
  const { admin } = useSkillsRoles();
  const [importing, setImporting] = useState(false);
  const rest = pathname.split("/").filter(Boolean).slice(1);
  const named = SECTIONS.find((s) => s.value !== "skills" && s.value === rest[0]);
  const section = named ?? SECTIONS[0]!;
  const detail = named ? rest.length >= 2 : rest.length > 0;
  const shown = SECTIONS.filter((s) => !s.admin || admin);
  const levels: RailLevel[] = [
    {
      id: "list",
      title: "Skills",
      href: section.to,
      content: (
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
          <Tabs
            label="Skills areas"
            tabs={shown.map((s) => ({ value: `area-${s.value}`, label: s.label }))}
            value={`area-${section.value}`}
            onChange={(v) => void navigate({ to: SECTIONS.find((s) => `area-${s.value}` === v)!.to })}
          />
          <div role="tabpanel" id={`panel-area-${section.value}`} aria-labelledby={`tab-area-${section.value}`}>
            {section.page()}
          </div>
          <ImportDialog canTemplate={canTemplate} open={importing} onClose={() => setImporting(false)} />
        </div>
      ),
    },
  ];
  if (detail) levels.push({ id: "detail", title: "Details", href: section.to, content: <Outlet />, backLabel: `Back to ${section.label.toLowerCase()}` });
  return <RailStack label="Skills" levels={levels} placeholder={<p className="type-body-large">Pick a skill to read it, see its versions and where it came from.</p>} />;
}
