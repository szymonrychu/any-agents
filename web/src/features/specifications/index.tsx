import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useState } from "react";
import { useSpecs } from "@/api";
import type { SpecStatus } from "@/api";
import { atLeast, useBreakpoint } from "@/app/breakpoints";
import { PaneHeader } from "@/app/PaneHeader";
import { QueryGate } from "@/app/LoadProblem";
import { RailStack } from "@/app/RailStack";
import type { RailLevel } from "@/app/RailStack";
import { Icon, Isolate, List, ListItem, Select, TextField } from "@/ui";
import { TenantPicker } from "../tenants/TenantPicker";
import { BoardPage, specHref } from "./board";
import { HistoryPage } from "./history";
import { STATUS_LABEL, SpecSections } from "./spec";
import { TasksPage } from "./tasks";
import "./specifications.css";

const ALL = "";

function ListPage() {
  const navigate = useNavigate();
  const [status, setStatus] = useState<SpecStatus | typeof ALL>(ALL);
  const [label, setLabel] = useState(ALL);
  const [externalRef, setExternalRef] = useState("");
  const labels = [...new Set((useSpecs().data ?? []).flatMap((s) => s.labels))].sort();
  const query = useSpecs({ status: status || undefined, label: label || undefined, externalRef: externalRef.trim() || undefined });
  return (
    <>
      <div className="spc-filters">
        <Select
          label="Status"
          value={status}
          onChange={(v) => setStatus(v as SpecStatus | typeof ALL)}
          options={[{ value: ALL, label: "All statuses" }, ...(Object.entries(STATUS_LABEL) as [SpecStatus, string][]).map(([value, text]) => ({ value, label: text }))]}
        />
        <Select label="Label" value={label} onChange={setLabel} options={[{ value: ALL, label: "All labels" }, ...labels.map((l) => ({ value: l, label: l }))]} />
        <TextField label="External ref" value={externalRef} onChange={(e) => setExternalRef(e.target.value)} />
      </div>
      <QueryGate query={query} what="The specifications did not load">
        {(specs) =>
          specs.length === 0 ? (
            <p className="type-body-medium spc-muted spc-pad">No specifications here.</p>
          ) : (
            <List kind="actions" label="Specifications">
              {specs.map((s) => {
                const to = specHref(s.name);
                return (
                  <ListItem
                    key={s.name}
                    href={to}
                    leading={<Icon name="description" />}
                    overline={STATUS_LABEL[s.status]}
                    supporting={`${s.title}, ${s.progress.done} of ${s.progress.total} tasks done`}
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
    </>
  );
}

interface Section {
  value: string;
  label: string;
  blurb: string;
  to: string;
  page: () => ReactNode;
}

const SECTIONS: Section[] = [
  { value: "board", label: "Board", blurb: "Every specification by status", to: "/specifications", page: () => <BoardPage /> },
  { value: "list", label: "List", blurb: "Filter by status, label or reference", to: "/specifications/list", page: () => <ListPage /> },
  { value: "tasks", label: "Tasks", blurb: "Work across specifications", to: "/specifications/tasks", page: () => <TasksPage /> },
  { value: "history", label: "History", blurb: "What changed and who did it", to: "/specifications/history", page: () => <HistoryPage /> },
];

function SectionsPane({ active }: { active: string }) {
  const navigate = useNavigate();
  return (
    <div className="list-pane">
      <PaneHeader title="Specifications" />
      <div className="spc-tenant">
        <TenantPicker service="sdd" />
      </div>
      <List kind="actions" label="Specifications areas">
        {SECTIONS.map((s) => (
          <ListItem
            key={s.value}
            href={s.to}
            selected={s.value === active}
            supporting={s.blurb}
            onClick={(e) => {
              e.preventDefault();
              void navigate({ to: s.to });
            }}
          >
            {s.label}
          </ListItem>
        ))}
      </List>
    </div>
  );
}

export default function Specifications() {
  const { pathname } = useLocation();
  const rest = pathname.split("/").filter(Boolean).slice(1);
  const named = SECTIONS.find((s) => s.value !== "board" && s.value === rest[0]);
  const section = named ?? SECTIONS[0]!;
  const detail = named ? rest.length >= 2 : rest.length > 0;
  const roomy = atLeast(useBreakpoint(), "expanded");
  const specName = !named && rest[0] ? decodeURIComponent(rest[0]) : undefined;
  const plainSpec = !!specName && (rest.length === 1 || (rest.length === 3 && rest[1] === "s"));
  const chosen = rest.length === 3;
  const showDetail = detail && (!plainSpec || chosen || roomy);
  const body = detail && section.value === "board" ? <ListPage /> : section.page();
  const levels: RailLevel[] = [
    { id: "sections", title: "Kinds of specifications", href: "/specifications", content: <SectionsPane active={section.value} /> },
    {
      id: section.value,
      title: section.label,
      href: section.to,
      content: (
        <div className="list-pane">
          <PaneHeader title={section.label} />
          {body}
        </div>
      ),
      backLabel: "Back to Specifications",
    },
  ];
  if (plainSpec) levels.push({ id: "spec-sections", title: "Sections of the specification", href: specHref(specName), content: <SpecSections name={specName} />, backLabel: `Back to ${section.label.toLowerCase()}` });
  if (showDetail) levels.push({ id: "detail", title: "Details", href: section.to, content: <Outlet />, backLabel: plainSpec ? "Back to the sections" : `Back to ${section.label.toLowerCase()}` });
  return <RailStack label="Specifications" levels={levels} placeholder={<p className="type-body-medium">Pick a specification to read its plan, tasks and the decisions that wait for you.</p>} />;
}
