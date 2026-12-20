import { Outlet, useLocation } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { createContext, useContext, useState } from "react";
import { mountable, useCan, useCreateSkillCategory, useDeleteSkillCategory, useRenameSkillCategory, useSkillCategories, useSkillsHome, useSkillsRoles } from "@/api";
import type { SkillCategory } from "@/api";
import { FilterChoice, FilterDialog, FilterTile } from "@/app/FilterTile";
import { RailDivider, RailNote, RailQuery } from "@/app/RailLane";
import { TabPanel } from "@/app/TabPanel";
import { ConfirmDelete } from "@/features/rag/collections";
import { Button, Checkbox, Dialog, IconButton, Isolate, MenuItem, RailTile, SearchField, TextField, useSnackbar } from "@/ui";
import type { IconName } from "@/ui";
import { ProjectGate } from "../projects/ProjectGate";
import { AddToTemplate } from "./AddToTemplate";
import { DeletedPage } from "./deleted";
import { GraphPage } from "./graph";
import { HistoryPage } from "./history";
import { ImportDialog } from "./ImportDialog";
import { NewSkillDialog } from "./newskill";
import { BrokenToolRefs, Proposed } from "./proposed";
import { READ_TABS, WRITE_TABS, skillHref } from "./skill";
import "./skills.css";

const BASE = "/skills";

interface Selection {
  selecting: boolean;
  setSelecting: (on: boolean) => void;
  picked: string[];
  setPicked: (update: (p: string[]) => string[]) => void;
}

const SelectionCtx = createContext<Selection>({ selecting: false, setSelecting: () => {}, picked: [], setPicked: () => {} });

function SelectionList() {
  const { picked, setPicked } = useContext(SelectionCtx);
  const groups = useSkillsHome().data?.groups ?? [];
  return (
    <section className="skl-select" aria-label="Select skills">
      {groups.map((g) => (
        <div key={g.category.name} role="group" aria-label={g.category.name}>
          <h2 className="type-title-small">{g.category.name}</h2>
          {g.skills.map((s) => (
            <div key={s.name} className="skl-pick">
              <Checkbox label={s.name} checked={picked.includes(s.name)} disabled={!mountable(s)} onChange={(on) => setPicked((p) => (on ? [...p, s.name] : p.filter((n) => n !== s.name)))} />
              {!mountable(s) && <span className="skl-muted type-body-small">not published yet</span>}
            </div>
          ))}
        </div>
      ))}
    </section>
  );
}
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

function SkillsLane() {
  const { pathname } = useLocation();
  const canTemplate = useCan("resource_apply");
  const { write } = useSkillsRoles();
  const [category, setCategory] = useState(ALL);
  const [q, setQ] = useState("");
  const [searching, setSearching] = useState(false);
  const [placing, setPlacing] = useState(false);
  const [managing, setManaging] = useState(false);
  const { selecting, setSelecting, picked, setPicked } = useContext(SelectionCtx);
  const categories = useSkillCategories().data ?? [];
  const query = useSkillsHome({ category: category || undefined, q: q.trim() || undefined });
  const selected = pathname.startsWith(`${BASE}/`) ? decodeURIComponent(pathname.slice(BASE.length + 1).split("/")[0] ?? "") : null;
  const listed = query.data ? (q.trim() ? query.data.found : query.data.groups.flatMap((g) => g.skills)) : [];
  const batch = listed.filter(mountable).map((s) => s.name);
  const stopSelecting = () => {
    setSelecting(false);
    setPicked(() => []);
  };
  return (
    <>
      <FilterTile count={(category ? 1 : 0) + (q.trim() ? 1 : 0)}>
        <FilterChoice on={category === ALL} onSelect={() => setCategory(ALL)}>
          All categories
        </FilterChoice>
        {categories.map((c) => (
          <FilterChoice key={c.name} on={category === c.name} onSelect={() => setCategory(c.name)}>
            {`${c.name} (${c.skills})`}
          </FilterChoice>
        ))}
        <MenuItem onSelect={() => setSearching(true)}>Search</MenuItem>
        {write && <MenuItem onSelect={() => setManaging(true)}>Manage categories</MenuItem>}
        {canTemplate && !selecting && <MenuItem onSelect={() => setSelecting(true)}>Select skills</MenuItem>}
        {canTemplate && category && !q.trim() && (
          <MenuItem disabled={batch.length === 0} onSelect={() => setPlacing(true)}>
            Add category to template
          </MenuItem>
        )}
      </FilterTile>
      {selecting && (
        <>
          <RailNote role="status">{`${picked.length} selected`}</RailNote>
          <RailTile label="Add to templates" icon="add" disabled={picked.length === 0} onClick={() => setPlacing(true)} />
          <RailTile label="Cancel" icon="close" onClick={stopSelecting} />
        </>
      )}
      <RailDivider />
      {!selecting && (
        <RailQuery query={{ ...query, data: query.data ? listed : undefined }} what="skills">
          {(rows) => rows.map((s) => <RailTile key={s.name} href={`${BASE}/${encodeURIComponent(s.name)}`} label={s.name} selected={s.name === selected} />)}
        </RailQuery>
      )}
      <FilterDialog open={searching} title="Search skills" onClose={() => setSearching(false)}>
        <SearchField label="Search skills" value={q} onChange={setQ} />
      </FilterDialog>
      <AddToTemplate
        names={selecting ? picked : batch}
        open={placing}
        onClose={() => {
          setPlacing(false);
          stopSelecting();
        }}
      />
      <CategoriesDialog open={managing} onClose={() => setManaging(false)} />
    </>
  );
}

function LatestPublishes() {
  const latest = useSkillsHome().data?.latest ?? [];
  if (latest.length === 0) return null;
  return (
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
  );
}

interface Section {
  value: string;
  label: string;
  to: string;
  icon: IconName;
  admin?: boolean;
  wide?: boolean;
  page?: () => ReactNode;
  list?: { title: string; hint: string; content: () => ReactNode };
}

const SECTIONS: Section[] = [
  { value: "graph", icon: "account_tree", label: "Graph", to: BASE, wide: true, page: () => <GraphPage /> },
  { value: "skills", icon: "bolt", label: "Skills", to: `${BASE}/list`, list: { title: "Skills", hint: "Pick a skill to read it.", content: () => <SkillsLane /> } },
  { value: "history", icon: "history", label: "History", to: `${BASE}/history`, page: () => <HistoryPage /> },
  { value: "deleted", icon: "delete", label: "Deleted", to: `${BASE}/deleted`, admin: true, page: () => <DeletedPage /> },
];

export default function Skills() {
  return (
    <ProjectGate title="Skills">
      <SkillsPanel />
    </ProjectGate>
  );
}

function SkillsPanel() {
  const { pathname } = useLocation();
  const canTemplate = useCan("resource_apply");
  const deleted = useSkillsHome().data?.deleted ?? null;
  const { write } = useSkillsRoles();
  const [importing, setImporting] = useState(false);
  const [creating, setCreating] = useState(false);
  const [selecting, setSelecting] = useState(false);
  const [picked, setPicked] = useState<string[]>([]);
  const rest = pathname.split("/").filter(Boolean).slice(1);
  const named = SECTIONS.find((s) => s.value !== "graph" && (s.value === "skills" ? "list" : s.value) === rest[0]);
  const section = named ?? SECTIONS[rest.length > 0 ? 1 : 0]!;
  const skillOpen = !named && rest.length > 0;
  const skill = skillOpen ? decodeURIComponent(rest[0] ?? "") : null;
  const tab = rest[1] ?? "skill";
  const shown = SECTIONS.filter((s) => !s.admin || deleted !== null);
  return (
    <SelectionCtx value={{ selecting, setSelecting, picked, setPicked }}>
      <TabPanel
        title="Skills"
        label="Skills sections"
        tabs={shown.map((s) => ({ ...s, badge: s.admin && deleted ? deleted : undefined }))}
        active={section.value}
        fill={!!section.wide}
        list={section.list && { title: section.list.title, hint: section.list.hint, content: section.list.content() }}
        inner={skill ? { title: "Skill sections", content: (write ? [...READ_TABS, ...WRITE_TABS] : READ_TABS).map((t) => <RailTile key={t.value} href={`${skillHref(skill)}/${t.value}`} label={t.label} selected={t.value === tab} />) } : undefined}
        detail={skillOpen ? <Outlet /> : undefined}
        actions={
          <>
            {write && <RailTile label="New" aria-label="New skill" icon="add" onClick={() => setCreating(true)} />}
            {canTemplate && <RailTile label="Import" aria-label="Import skills" icon="upload" onClick={() => setImporting(true)} />}
          </>
        }
      >
        {section.list && selecting ? (
          <SelectionList />
        ) : section.list ? (
          <>
            <LatestPublishes />
            <Proposed />
            <BrokenToolRefs />
          </>
        ) : (
          section.page?.()
        )}
      </TabPanel>
      <ImportDialog open={importing} onClose={() => setImporting(false)} />
      <NewSkillDialog open={creating} onClose={() => setCreating(false)} />
    </SelectionCtx>
  );
}
