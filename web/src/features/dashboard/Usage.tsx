import { useState } from "react";
import type { UsageRange } from "@/api";
import { useUsageEvents } from "@/api";
import { LoadProblem } from "@/app/LoadProblem";
import { plural } from "@/features/agents/lib/format";
import { useNow } from "@/features/agents/lib/now";
import { BarChart, FilterChip, FilterChipSet } from "@/ui";
import { bucketsOf } from "./model";

const RANGES: { id: UsageRange; label: string }[] = [
  { id: "24h", label: "24 hours" },
  { id: "7d", label: "7 days" },
  { id: "30d", label: "30 days" },
];

export function UsageBlock() {
  const [range, setRange] = useState<UsageRange>("24h");
  const q = useUsageEvents(range);
  const now = useNow();
  const buckets = q.data ? bucketsOf(q.data.runs, q.data.sessions, range, now) : [];
  const total = (key: "sessions" | "succeeded" | "failed") => buckets.reduce((n, b) => n + b[key], 0);
  const format = new Intl.DateTimeFormat([], range === "24h" ? { weekday: "short", hour: "numeric" } : { month: "short", day: "numeric" });
  return (
    <section aria-labelledby="dash-usage" className="dash-section">
      <h2 id="dash-usage" className="type-title-large">
        Usage
      </h2>
      <FilterChipSet label="Time range">
        {RANGES.map((r) => (
          <FilterChip key={r.id} selected={range === r.id} onSelectedChange={() => setRange(r.id)}>
            {r.label}
          </FilterChip>
        ))}
      </FilterChipSet>
      {q.isError ? (
        <LoadProblem what="Usage could not be loaded" error={q.error} onRetry={() => void q.refetch()} works="The rest of the page is current." />
      ) : q.data ? (
        <>
          <p className="type-body-medium" data-testid="usage-summary">
            {plural(total("sessions"), "session")} started, {plural(total("succeeded"), "run")} succeeded, {total("failed")} failed.
          </p>
          <BarChart
            label={`Sessions started and runs finished, last ${RANGES.find((r) => r.id === range)!.label}`}
            series={[
              { name: "Sessions started", tone: "primary" },
              { name: "Runs succeeded", tone: "success" },
              { name: "Runs failed", tone: "error" },
            ]}
            buckets={buckets.map((b) => ({ label: format.format(b.start), values: [b.sessions, b.succeeded, b.failed] }))}
          />
        </>
      ) : null}
    </section>
  );
}
