import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useState } from "react";
import { useSpecs } from "@/api";
import type { SpecStatus } from "@/api";
import { PaneHeader } from "@/app/PaneHeader";
import { QueryGate } from "@/app/LoadProblem";
import { atLeast, useBreakpoint } from "@/app/breakpoints";
import { RailStack } from "@/app/RailStack";
import type { RailLevel } from "@/app/RailStack";
import { Icon, Isolate, List, ListItem, Select, Tabs, TextField } from "@/ui";
import { TenantPicker } from "../tenants/TenantPicker";
import { BoardPage, specHref } from "./board";
import { HistoryPage } from "./history";
import { STATUS_LABEL } from "./spec";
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
  to: string;
  wide?: boolean;
  page: () => ReactNode;
}

const SECTIONS: Section[] = [
  { value: "board", label: "Board", to: "/specifications", wide: true, page: () => <BoardPage /> },
  { value: "list", label: "List", to: "/specifications/list", page: () => <ListPage /> },
  { value: "tasks", label: "Tasks", to: "/specifications/tasks", page: () => <TasksPage /> },
  { value: "history", label: "History", to: "/specifications/history", page: () => <HistoryPage /> },
];

export default function Specifications() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const roomy = atLeast(useBreakpoint(), "expanded");
  const rest = pathname.split("/").filter(Boolean).slice(1);
  const named = SECTIONS.find((s) => s.value !== "board" && s.value === rest[0]);
  const section = named ?? SECTIONS[0]!;
  const detail = named ? rest.length >= 2 : rest.length > 0;
  const inWide = !!section.wide && !detail && roomy;
  const panel = (
    <div role="tabpanel" id={`panel-area-${section.value}`} aria-labelledby={`tab-area-${section.value}`}>
      {section.page()}
    </div>
  );
  const levels: RailLevel[] = [
    {
      id: "list",
      title: "Specifications",
      href: section.to,
      content: (
        <div className="list-pane">
          <PaneHeader title="Specifications" actions={<TenantPicker service="sdd" />} />
          <Tabs
            label="Specifications areas"
            tabs={SECTIONS.map((s) => ({ value: `area-${s.value}`, label: s.label }))}
            value={`area-${section.value}`}
            onChange={(v) => void navigate({ to: SECTIONS.find((s) => `area-${s.value}` === v)!.to })}
          />
          {!inWide && panel}
        </div>
      ),
    },
  ];
  if (inWide) levels.push({ id: "wide", title: section.label, href: section.to, content: <><PaneHeader title="Specifications" subtitle={section.label} />{panel}</> });
  if (detail) levels.push({ id: "detail", title: "Details", href: section.to, content: <Outlet />, backLabel: `Back to ${section.label.toLowerCase()}` });
  return <RailStack label="Specifications" levels={levels} placeholder={<p className="type-body-medium">Pick a specification to read its plan, tasks and the decisions that wait for you.</p>} />;
}
