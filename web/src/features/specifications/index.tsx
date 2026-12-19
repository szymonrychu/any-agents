import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useState } from "react";
import { useSpecs } from "@/api";
import type { SpecStatus } from "@/api";
import { PaneHeader } from "@/app/PaneHeader";
import { QueryGate } from "@/app/LoadProblem";
import { RailStack } from "@/app/RailStack";
import type { RailLevel } from "@/app/RailStack";
import { Icon, Isolate, List, ListItem, Select, Tabs, TextField } from "@/ui";
import { TenantPicker } from "../tenants/TenantPicker";
import { BoardPage, specHref } from "./board";
import { STATUS_LABEL } from "./spec";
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
            <p className="type-body-large spc-muted spc-pad">No specifications here.</p>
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
];

export default function Specifications() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const rest = pathname.split("/").filter(Boolean).slice(1);
  const section = SECTIONS.find((s) => s.value === rest[0]) ?? SECTIONS[0]!;
  const detail = rest.length > 0 && !SECTIONS.some((s) => s.value === rest[0] && s.value !== "board");
  const levels: RailLevel[] = [
    {
      id: "list",
      title: "Specifications",
      href: section.to,
      content: (
        <div className="list-pane">
          <PaneHeader title="Specifications" actions={<TenantPicker service="sdd" />} />
          <Tabs label="Specification sections" tabs={SECTIONS} value={section.value} onChange={(v) => void navigate({ to: SECTIONS.find((s) => s.value === v)!.to })} />
          {section.page()}
        </div>
      ),
    },
  ];
  if (detail) levels.push({ id: "detail", title: "Details", href: section.to, content: <Outlet />, backLabel: `Back to ${section.label.toLowerCase()}` });
  return <RailStack label="Specifications" levels={levels} placeholder={<p className="type-body-large">Pick a specification to read its plan, tasks and the decisions that wait for you.</p>} />;
}
