import { useLocation, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { useRagJob, useRagJobs } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { FilterChoice, FilterTile } from "@/app/FilterTile";
import { PaneHeader } from "@/app/PaneHeader";
import { RailDivider, RailQuery } from "@/app/RailLane";
import { RailTile } from "@/ui";
import "./rag.css";

const STATUSES = ["queued", "running", "done", "failed", "dead"];
const KINDS = ["embed_document", "restamp_acl", "reembed_collection", "gc_tombstones"];

export function JobsLane() {
  const { pathname, searchStr } = useLocation();
  const [status, setStatus] = useState(new URLSearchParams(searchStr).get("status") ?? "");
  const [kind, setKind] = useState("");
  const jobs = useRagJobs({ status: status || undefined, kind: kind || undefined });
  const selected = pathname.startsWith("/rag/jobs/") ? decodeURIComponent(pathname.split("/")[3] ?? "") : null;
  return (
    <>
      <FilterTile count={(status ? 1 : 0) + (kind ? 1 : 0)}>
        <FilterChoice on={status === ""} onSelect={() => setStatus("")}>
          Any status
        </FilterChoice>
        {STATUSES.map((v) => (
          <FilterChoice key={v} on={status === v} onSelect={() => setStatus(v)}>
            {v}
          </FilterChoice>
        ))}
        <FilterChoice on={kind === ""} onSelect={() => setKind("")}>
          Any kind
        </FilterChoice>
        {KINDS.map((v) => (
          <FilterChoice key={v} on={kind === v} onSelect={() => setKind(v)}>
            {v}
          </FilterChoice>
        ))}
      </FilterTile>
      <RailDivider />
      <RailQuery query={jobs} what="jobs">
        {(rows) => rows.map((j) => <RailTile key={j.id} href={`/rag/jobs/${encodeURIComponent(j.id)}`} label={j.id} selected={j.id === selected} />)}
      </RailQuery>
    </>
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
