import { useLocation, useNavigate, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { useRagJob, useRagJobs } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Icon, Isolate, List, ListItem, Select } from "@/ui";
import "./rag.css";

const STATUSES = ["queued", "running", "done", "failed", "dead"];
const KINDS = ["embed_document", "restamp_acl", "reembed_collection", "gc_tombstones"];
const any = (label: string, values: string[]) => [{ value: "", label }, ...values.map((v) => ({ value: v, label: v }))];

export function JobsPage() {
  const navigate = useNavigate();
  const { searchStr } = useLocation();
  const [status, setStatus] = useState(new URLSearchParams(searchStr).get("status") ?? "");
  const [kind, setKind] = useState("");
  const jobs = useRagJobs({
    status: status || undefined,
    kind: kind || undefined,
  });
  return (
    <div className="rag-page">
      <div className="rag-filters">
        <Select label="Status" value={status} onChange={setStatus} options={any("Any status", STATUSES)} />
        <Select label="Kind" value={kind} onChange={setKind} options={any("Any kind", KINDS)} />
      </div>
      <QueryGate query={jobs} what="The jobs did not load">
        {(rows) =>
          rows.length === 0 ? (
            <p className="type-body-medium rag-muted rag-pad">No jobs match.</p>
          ) : (
            <List kind="actions" label="Jobs">
              {rows.map((j) => {
                const to = `/rag/jobs/${encodeURIComponent(j.id)}`;
                return (
                  <ListItem
                    key={j.id}
                    href={to}
                    leading={<Icon name="sync" />}
                    supporting={`${j.kind}, ${j.status}`}
                    onClick={(e) => {
                      e.preventDefault();
                      void navigate({ href: to });
                    }}
                  >
                    <Isolate>{j.id}</Isolate>
                  </ListItem>
                );
              })}
            </List>
          )
        }
      </QueryGate>
    </div>
  );
}

export function JobPage() {
  const { id } = useParams({ strict: false });
  const job = useRagJob(id);
  return (
    <>
      <PaneHeader title={id ?? "Job"} subtitle="Job" />
      <QueryGate query={job} what="The job did not load">
        {(j) => (
          <div className="rag-detail" data-testid="rag-job">
            <dl className="rag-facts type-body-medium" aria-label="Job">
              {(
                [
                  ["Kind", j.kind],
                  ["Status", j.status],
                  ["Attempts", String(j.attempts)],
                  ["Last error", j.lastError || "none"],
                  ["Created", j.createdAt],
                  ["Updated", j.updatedAt],
                ] as const
              ).map(([k, v]) => (
                <div key={k} className="rag-fact">
                  <dt>{k}</dt>
                  <dd>{v}</dd>
                </div>
              ))}
            </dl>
          </div>
        )}
      </QueryGate>
    </>
  );
}
