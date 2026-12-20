import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useState } from "react";
import { useSpecs } from "@/api";
import type { SpecStatus } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { TabPanel } from "@/app/TabPanel";
import { Icon, Isolate, List, ListItem, RailTile, Select, TextField } from "@/ui";
import type { IconName } from "@/ui";
import { TenantPicker } from "../tenants/TenantPicker";
import { BoardPage, specHref } from "./board";
import { HistoryPage } from "./history";
import { STATUS_LABEL } from "./spec";
import { SpecFormDialog } from "./specform";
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
  icon: IconName;
  page: () => ReactNode;
}

const SECTIONS: Section[] = [
  { value: "board", icon: "view_kanban", label: "Board", to: "/specifications", page: () => <BoardPage /> },
  { value: "list", icon: "list", label: "List", to: "/specifications/list", page: () => <ListPage /> },
  { value: "tasks", icon: "task_alt", label: "Tasks", to: "/specifications/tasks", page: () => <TasksPage /> },
  { value: "history", icon: "history", label: "History", to: "/specifications/history", page: () => <HistoryPage /> },
];

export default function Specifications() {
  const { pathname } = useLocation();
  const [creating, setCreating] = useState(false);
  const rest = pathname.split("/").filter(Boolean).slice(1);
  const named = SECTIONS.find((s) => s.value !== "board" && s.value === rest[0]);
  const section = named ?? SECTIONS[rest.length > 0 ? 1 : 0]!;
  const detail = named ? rest.length >= 2 : rest.length > 0;
  return (
    <>
      <TabPanel
        title="Specifications"
        label="Specifications areas"
        tabs={SECTIONS}
        active={section.value}
        tenant={<TenantPicker service="sdd" />}
        actions={<RailTile label="New" aria-label="New specification" icon="add" onClick={() => setCreating(true)} />}
        detail={detail ? <Outlet /> : undefined}
      >
        {section.page()}
      </TabPanel>
      <SpecFormDialog open={creating} onClose={() => setCreating(false)} />
    </>
  );
}
