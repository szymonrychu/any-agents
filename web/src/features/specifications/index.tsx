import { Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useSpecs } from "@/api";
import type { SpecStatus } from "@/api";
import { ListDetail } from "@/app/ListDetail";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { isBelow } from "@/app/useChildSelected";
import { Icon, Isolate, List, ListItem, Select } from "@/ui";
import { TenantPicker } from "../tenants/TenantPicker";
import { STATUS_LABEL } from "./spec";
import "./specifications.css";

const BASE = "/specifications";
const ALL = "";

export default function Specifications() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const [status, setStatus] = useState<SpecStatus | typeof ALL>(ALL);
  const [label, setLabel] = useState(ALL);
  const labels = [...new Set((useSpecs().data ?? []).flatMap((s) => s.labels))].sort();
  const query = useSpecs({ status: status || undefined, label: label || undefined });
  const selected = isBelow(pathname, BASE) ? decodeURIComponent(pathname.slice(BASE.length + 1).split("/")[0] ?? "") : null;
  return (
    <ListDetail
      hasSelection={selected !== null}
      backTo={BASE}
      listLabel="Specifications list"
      placeholder={<p className="type-body-large">Pick a specification to read its plan, tasks and the decisions that wait for you.</p>}
      detail={<Outlet />}
      list={
        <div className="list-pane">
          <PaneHeader title="Specifications" actions={<TenantPicker service="sdd" />} />
          <div className="spc-filters">
            <Select
              label="Status"
              value={status}
              onChange={(v) => setStatus(v as SpecStatus | typeof ALL)}
              options={[{ value: ALL, label: "All statuses" }, ...(Object.entries(STATUS_LABEL) as [SpecStatus, string][]).map(([value, label]) => ({ value, label }))]}
            />
            <Select label="Label" value={label} onChange={setLabel} options={[{ value: ALL, label: "All labels" }, ...labels.map((l) => ({ value: l, label: l }))]} />
          </div>
          <QueryGate query={query} what="The specifications did not load">
            {(specs) =>
              specs.length === 0 ? (
                <p className="type-body-large spc-muted spc-pad">No specifications here.</p>
              ) : (
                <List kind="actions" label="Specifications">
                  {specs.map((s) => {
                    const to = `${BASE}/${encodeURIComponent(s.name)}`;
                    return (
                      <ListItem
                        key={s.name}
                        href={to}
                        selected={s.name === selected}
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
        </div>
      }
    />
  );
}
