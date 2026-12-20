import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useState } from "react";
import { useSpecs } from "@/api";
import type { SpecStatus } from "@/api";
import { atLeast, useBreakpoint } from "@/app/breakpoints";
import { PaneHeader } from "@/app/PaneHeader";
import { QueryGate } from "@/app/LoadProblem";
import { DEFAULT_PANE, PaneContext } from "@/app/PaneHeader";
import { useShellView } from "@/app/shellContext";
import { Button, Icon, Isolate, List, ListItem, Select, TextField } from "@/ui";
import { TenantPicker } from "../tenants/TenantPicker";
import { BoardPage, specHref } from "./board";
import { HistoryPage } from "./history";
import { STATUS_LABEL } from "./spec";
import { SpecTabs } from "./tabs";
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
  page: () => ReactNode;
}

const SECTIONS: Section[] = [
  { value: "board", label: "Board", to: "/specifications", page: () => <BoardPage /> },
  { value: "list", label: "List", to: "/specifications/list", page: () => <ListPage /> },
  { value: "tasks", label: "Tasks", to: "/specifications/tasks", page: () => <TasksPage /> },
  { value: "history", label: "History", to: "/specifications/history", page: () => <HistoryPage /> },
];

export default function Specifications() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const wide = atLeast(useBreakpoint(), "expanded");
  const bar = useShellView().barMode;
  const rest = pathname.split("/").filter(Boolean).slice(1);
  const named = SECTIONS.find((s) => s.value !== "board" && s.value === rest[0]);
  const section = named ?? SECTIONS[0]!;
  const detail = named ? rest.length >= 2 : rest.length > 0;
  const back = () => void navigate({ to: section.to });
  const backLabel = `Back to ${section.label.toLowerCase()}`;
  return (
    <div className="spc-root" data-wide={wide ? "" : undefined} aria-label="Specifications">
      {detail ? (
        <PaneContext value={{ ...DEFAULT_PANE, onBack: back, backLabel }}>
          {!bar && (
            <div className="spc-back">
              <Button variant="text" icon="arrow_back" onClick={back}>
                {backLabel}
              </Button>
            </div>
          )}
          <Outlet />
        </PaneContext>
      ) : (
        <>
          <PaneHeader title="Specifications" />
          <div className="spc-tenant">
            <TenantPicker service="sdd" />
          </div>
          <SpecTabs label="Specifications areas" tabs={SECTIONS.map((s) => ({ value: s.value, label: s.label }))} value={section.value} onSelect={(v) => void navigate({ to: SECTIONS.find((s) => s.value === v)!.to })} />
          <div role="tabpanel" id={`panel-${section.value}`} aria-labelledby={`tab-${section.value}`} className="spc-body">
            {section.page()}
          </div>
        </>
      )}
    </div>
  );
}
