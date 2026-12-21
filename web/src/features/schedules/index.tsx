import { useMemo } from "react";
import { useCan, useProjects, useSchedules } from "@/api";
import { TriggersLayout } from "../triggers/TriggersLayout";
import type { TriggerRow } from "../triggers/rows";
import { CreateSchedule } from "./CreateSchedule";
import type { ScheduleCopy } from "./CreateSchedule";
import { boundProject, projectTitle, rowOf } from "./model";

export default function Schedules() {
  const q = useSchedules();
  const canCreate = useCan("schedule_put");
  const { projects, chosen } = useProjects();
  const rows = useMemo<TriggerRow[] | undefined>(() => q.data?.map((s) => rowOf(s, projectTitle(boundProject(s, chosen), projects))), [q.data, projects, chosen]);
  return (
    <TriggersLayout<TriggerRow, ScheduleCopy>
      base="/schedules"
      title="Schedules"
      singular="schedule"
      rows={rows}
      isLoading={q.isLoading}
      error={q.error}
      onRetry={() => void q.refetch()}
      emptyText="A schedule starts an agent at the times you choose, for example every Monday at 06:00."
      canCreate={canCreate}
      placeholder="Pick a schedule to see when it runs."
      renderCreate={(p) => <CreateSchedule {...p} />}
    />
  );
}
