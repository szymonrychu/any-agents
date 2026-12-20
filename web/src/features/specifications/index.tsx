import { Outlet, useLocation } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useState } from "react";
import { useSpecs } from "@/api";
import type { SpecStatus } from "@/api";
import { FilterChoice, FilterDialog, FilterTile } from "@/app/FilterTile";
import { RailDivider, RailQuery } from "@/app/RailLane";
import { TabPanel } from "@/app/TabPanel";
import { MenuItem, RailTile, TextField } from "@/ui";
import type { IconName } from "@/ui";
import { TenantPicker } from "../tenants/TenantPicker";
import { BoardPage, specHref } from "./board";
import { HistoryPage } from "./history";
import { STATUS_LABEL } from "./spec";
import { SpecFormDialog } from "./specform";
import { TasksLane } from "./tasks";
import "./specifications.css";

const ALL = "";

function SpecsLane() {
  const { pathname } = useLocation();
  const [status, setStatus] = useState<SpecStatus | typeof ALL>(ALL);
  const [label, setLabel] = useState(ALL);
  const [externalRef, setExternalRef] = useState("");
  const [asking, setAsking] = useState(false);
  const labels = [...new Set((useSpecs().data ?? []).flatMap((s) => s.labels))].sort();
  const query = useSpecs({ status: status || undefined, label: label || undefined, externalRef: externalRef.trim() || undefined });
  const selected = pathname.startsWith("/specifications/") ? decodeURIComponent(pathname.split("/")[2] ?? "") : null;
  return (
    <>
      <FilterTile count={(status ? 1 : 0) + (label ? 1 : 0) + (externalRef.trim() ? 1 : 0)}>
        <FilterChoice on={status === ALL} onSelect={() => setStatus(ALL)}>
          All statuses
        </FilterChoice>
        {(Object.entries(STATUS_LABEL) as [SpecStatus, string][]).map(([value, text]) => (
          <FilterChoice key={value} on={status === value} onSelect={() => setStatus(value)}>
            {text}
          </FilterChoice>
        ))}
        <FilterChoice on={label === ALL} onSelect={() => setLabel(ALL)}>
          All labels
        </FilterChoice>
        {labels.map((l) => (
          <FilterChoice key={l} on={label === l} onSelect={() => setLabel(l)}>
            {l}
          </FilterChoice>
        ))}
        <MenuItem onSelect={() => setAsking(true)}>External ref</MenuItem>
      </FilterTile>
      <RailDivider />
      <RailQuery query={query} what="specifications">
        {(rows) => rows.map((s) => <RailTile key={s.name} href={specHref(s.name)} label={s.name} selected={s.name === selected} />)}
      </RailQuery>
      <FilterDialog open={asking} title="External ref" onClose={() => setAsking(false)}>
        <TextField label="External ref" value={externalRef} onChange={(e) => setExternalRef(e.target.value)} />
      </FilterDialog>
    </>
  );
}

interface Section {
  value: string;
  label: string;
  to: string;
  icon: IconName;
  page?: () => ReactNode;
  list?: { title: string; hint: string; content: () => ReactNode };
}

const SECTIONS: Section[] = [
  { value: "board", icon: "view_kanban", label: "Board", to: "/specifications", page: () => <BoardPage /> },
  { value: "list", icon: "list", label: "List", to: "/specifications/list", list: { title: "Specifications", hint: "Pick a specification to read its plan.", content: () => <SpecsLane /> } },
  { value: "tasks", icon: "task_alt", label: "Tasks", to: "/specifications/tasks", list: { title: "Tasks", hint: "Pick a task to see what blocks it.", content: () => <TasksLane /> } },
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
        list={section.list && { title: section.list.title, hint: section.list.hint, content: section.list.content() }}
        detail={detail ? <Outlet /> : undefined}
      >
        {section.page?.()}
      </TabPanel>
      <SpecFormDialog open={creating} onClose={() => setCreating(false)} />
    </>
  );
}
