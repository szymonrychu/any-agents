import { useMemo } from "react";
import { useSchedules } from "@/api";
import { TriggersLayout } from "../triggers/TriggersLayout";
import type { TriggerRow } from "../triggers/rows";
import { useNow } from "../triggers/useNow";
import { CreateSchedule } from "./CreateSchedule";
import type { ScheduleDraft } from "./CreateSchedule";
import { nextRun } from "./form";

export default function Schedules() {
  const q = useSchedules();
  const now = useNow();
  // The next run is worked out here from the cron and the zone, not read from the server.
  const rows = useMemo<TriggerRow[] | undefined>(
    () =>
      q.data?.map((s) => ({ id: s.id, name: s.name, enabled: s.enabled, agent: s.agent, lastRun: s.lastRun, nextAt: nextRun(s, now), tz: s.timezone })),
    [q.data, now],
  );
  return (
    <TriggersLayout<TriggerRow, ScheduleDraft>
      base="/schedules"
      title="Schedules"
      singular="schedule"
      rows={rows}
      isLoading={q.isLoading}
      error={q.error}
      onRetry={() => void q.refetch()}
      emptyText="A schedule starts an agent at the times you choose, for example every Monday at 06:00."
      placeholder="Pick a schedule to see when it runs."
      renderCreate={(p) => <CreateSchedule {...p} />}
    />
  );
}
