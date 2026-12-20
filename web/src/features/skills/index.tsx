import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useState } from "react";
import { mountable, skillEntry, useCan, useCreateSkillCategory, useDeleteSkillCategory, useRenameSkillCategory, useSkillCategories, useSkillsHome, useSkillsRoles } from "@/api";
import type { SkillCategory } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { RailStack } from "@/app/RailStack";
import { SectionsPane } from "@/app/SectionsPane";
import type { RailLevel } from "@/app/RailStack";
import { ConfirmDelete } from "@/features/rag/collections";
import { Button, Dialog, IconButton, Isolate, List, ListItem, SearchField, Select, TextField, useSnackbar } from "@/ui";
import { TenantPicker } from "../tenants/TenantPicker";
import { AddToTemplate } from "./AddToTemplate";
import { DeletedPage } from "./deleted";
import { GraphPage } from "./graph";
import { HistoryPage } from "./history";
import { ImportDialog } from "./ImportDialog";
import { NewSkillDialog } from "./newskill";
import { READ_TABS, WRITE_TABS } from "./skill";
import "./skills.css";

const BASE = "/skills";
const ALL = "";

function CategoriesDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const snackbar = useSnackbar();
  const categories = useSkillCategories().data ?? [];
  const create = useCreateSkillCategory();
  const rename = useRenameSkillCategory();
  const remove = useDeleteSkillCategory();
  const [name, setName] = useState("");
  const [renaming, setRenaming] = useState<SkillCategory | null>(null);
  const [to, setTo] = useState("");
  const [asking, setAsking] = useState<SkillCategory | null>(null);
  const fail = (e: Error) => snackbar.show({ message: e.message });
  return (
    <>
      <Dialog
        open={open}
        onClose={onClose}
        title="Categories"
        actions={
          <Button variant="text" onClick={onClose}>
            Close
          </Button>
        }
      >
        <div className="skl-form">
          <ul className="skl-rows type-body-medium" aria-label="Categories">
            {categories.map((c) => (
              <li key={c.name}>
                <Isolate>{c.name}</Isolate> <span className="skl-muted">{`${c.skills} skills`}</span>
                <IconButton
                  icon="edit"
                  label={`Rename ${c.name}`}
                  onClick={() => {
                    setRenaming(c);
                    setTo(c.name);
                  }}
                />
                <IconButton icon="delete" label={`Delete ${c.name}`} onClick={() => setAsking(c)} />
              </li>
            ))}
          </ul>
          {renaming && (
            <>
              <TextField label="New name" value={to} onChange={(e) => setTo(e.target.value)} autoComplete="off" spellCheck={false} />
              <div className="skl-actions">
                <Button
                  variant="filled"
                  disabled={rename.isPending || to.trim() === "" || to.trim() === renaming.name}
                  onClick={() => rename.mutate({ name: renaming.name, to: to.trim(), rev: renaming.rev }, { onSuccess: () => setRenaming(null), onError: fail })}
                >
                  Rename category
                </Button>
                <Button variant="text" onClick={() => setRenaming(null)}>
                  Cancel
                </Button>
              </div>
            </>
          )}
          <TextField label="New category" value={name} onChange={(e) => setName(e.target.value)} autoComplete="off" spellCheck={false} />
          <div>
            <Button variant="tonal" icon="add" disabled={create.isPending || name.trim() === ""} onClick={() => create.mutate(name.trim(), { onSuccess: () => setName(""), onError: fail })}>
              Add category
            </Button>
          </div>
        </div>
      </Dialog>
      <ConfirmDelete
        open={asking !== null}
        title={`Delete ${asking?.name ?? ""}?`}
        pending={remove.isPending}
        onClose={() => setAsking(null)}
        onConfirm={() =>
          asking &&
          remove.mutate(
            { name: asking.name, rev: asking.rev },
            {
              onSuccess: () => setAsking(null),
              onError: (e) => {
                setAsking(null);
                fail(e);
              },
            },
          )
        }
      >
        <p>Only a category without skills can be deleted.</p>
      </ConfirmDelete>
    </>
  );
}

function HomePage() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const canTemplate = useCan("resource_apply");
  const { write } = useSkillsRoles();
  const [category, setCategory] = useState(ALL);
  const [q, setQ] = useState("");
  const [placing, setPlacing] = useState(false);
  const [managing, setManaging] = useState(false);
  const categories = useSkillCategories().data ?? [];
  const query = useSkillsHome({ category: category || undefined, q: q.trim() || undefined });
  const latest = query.data?.latest ?? [];
  const selected = pathname.startsWith(`${BASE}/`) ? decodeURIComponent(pathname.slice(BASE.length + 1).split("/")[0] ?? "") : null;
  const listed = query.data ? (q.trim() ? query.data.found : query.data.groups.flatMap((g) => g.skills)) : [];
  const batch = listed.flatMap((s) => skillEntry(s) ?? []);
  return (
    <>
      <div className="skl-filters">
        <div className="skl-filters__search">
          <SearchField label="Search skills" value={q} onChange={setQ} />
        </div>
        <Select label="Category" value={category} onChange={setCategory} options={[{ value: ALL, label: "All categories" }, ...categories.map((c) => ({ value: c.name, label: `${c.name} (${c.skills})` }))]} />
        {write && (
          <div className="skl-filters__wide">
            <Button variant="text" icon="edit" onClick={() => setManaging(true)}>
              Manage categories
            </Button>
          </div>
        )}
        {canTemplate && category && !q.trim() && (
          <div className="skl-filters__wide">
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
        {() =>
          listed.length === 0 ? (
            <p className="type-body-medium skl-muted skl-pad">No skills here. Import some from a GitHub repository.</p>
          ) : (
            <List kind="actions" label="Skills">
              {listed.map((s) => {
                const to = `${BASE}/${encodeURIComponent(s.name)}`;
                return (
                  <ListItem
                    key={s.name}
                    href={to}
                    selected={s.name === selected}
                    supporting={category ? (mountable(s) ? undefined : "written in any-skills") : mountable(s) ? s.category : `${s.category}, written in any-skills`}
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
      <CategoriesDialog open={managing} onClose={() => setManaging(false)} />
    </>
  );
}

interface Section {
  value: string;
  label: string;
  to: string;
  admin?: boolean;
  wide?: boolean;
  page: () => ReactNode;
}

const SECTIONS: Section[] = [
  { value: "graph", label: "Graph", to: BASE, wide: true, page: () => <GraphPage /> },
  { value: "skills", label: "Skills", to: `${BASE}/list`, page: () => <HomePage /> },
  { value: "history", label: "History", to: `${BASE}/history`, page: () => <HistoryPage /> },
  { value: "deleted", label: "Deleted", to: `${BASE}/deleted`, admin: true, page: () => <DeletedPage /> },
];

export default function Skills() {
  const { pathname } = useLocation();
  const canTemplate = useCan("resource_apply");
  const deleted = useSkillsHome().data?.deleted ?? null;
  const { write } = useSkillsRoles();
  const [importing, setImporting] = useState(false);
  const [creating, setCreating] = useState(false);
  const rest = pathname.split("/").filter(Boolean).slice(1);
  const picking = rest[0] === "sections";
  const named = SECTIONS.find((s) => s.value !== "graph" && (s.value === "skills" ? "list" : s.value) === rest[0]);
  const section = named ?? SECTIONS[rest.length > 0 ? 1 : 0]!;
  const skillName = !named && !picking && rest[0] !== undefined ? decodeURIComponent(rest[0]) : undefined;
  const tab = rest[1] ?? "skill";
  const detail = !!named && rest.length >= 2;
  const shown = SECTIONS.filter((s) => !s.admin || deleted !== null);
  const fill = !!section.wide;
  const levels: RailLevel[] = [
    {
      id: "sections",
      title: "Skills",
      href: `${BASE}/sections`,
      content: (
        <SectionsPane
          title="Skills"
          label="Skills sections"
          items={shown}
          active={section.value}
          tenant={<TenantPicker service="skills" />}
        />
      ),
    },
  ];
  if (!picking) {
    levels.push({
      id: section.value,
      title: section.label,
      href: section.to,
      backLabel: "Back to Skills sections",
      content: (
        <div className={fill ? "list-pane list-pane--fill" : "list-pane"}>
          <PaneHeader
            title={section.label}
            actions={
              <>
                {write && (
                  <Button variant="tonal" icon="add" onClick={() => setCreating(true)}>
                    New skill
                  </Button>
                )}
                {canTemplate && (
                  <Button variant="tonal" icon="add" aria-label="Import skills" onClick={() => setImporting(true)}>
                    Import
                  </Button>
                )}
              </>
            }
          />
          <div className={fill ? "panel-fill" : undefined}>{section.page()}</div>
          <ImportDialog canTemplate={canTemplate} open={importing} onClose={() => setImporting(false)} />
          <NewSkillDialog open={creating} onClose={() => setCreating(false)} />
        </div>
      ),
    });
  }
  if (skillName !== undefined) {
    const base = `${BASE}/${encodeURIComponent(skillName)}`;
    levels.push({
      id: "skill-tabs",
      title: skillName,
      href: `${base}/tabs`,
      backLabel: "Back to skills",
      content: <SectionsPane title={skillName} label="Skill sections" items={(write ? [...READ_TABS, ...WRITE_TABS] : READ_TABS).map((t) => ({ ...t, to: `${base}/${t.value}` }))} active={tab} />,
    });
    if (tab !== "tabs") levels.push({ id: "detail", title: tab, href: `${base}/tabs`, content: <Outlet />, backLabel: "Back to skill sections" });
  }
  if (detail) levels.push({ id: "detail", title: "Details", href: section.to, content: <Outlet />, backLabel: `Back to ${section.label.toLowerCase()}` });
  return <RailStack label="Skills" levels={levels} placeholder={<p className="type-body-medium">Pick a section.</p>} />;
}
