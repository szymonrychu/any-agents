import { useQueryClient } from "@tanstack/react-query";
import { useNavigate, useParams } from "@tanstack/react-router";
import { useState } from "react";
import {
  isApiError,
  keys,
  useCan,
  useDeleteSchedule,
  useProjects,
  usePutSchedule,
  useRunScheduleNow,
  useSchedule,
  useSetSchedulePaused,
  useSpecSchema,
} from "@/api";
import type { Schedule } from "@/api";
import { PaneHeader } from "@/app/PaneHeader";
import { Button, Switch, useSnackbar, Isolate } from "@/ui";
import { SpecEditor } from "../triggers/SpecEditor";
import { SpecList } from "../triggers/SpecList";
import { ErrorState, ListSkeleton } from "../triggers/States";
import { TriggerFrame } from "../triggers/TriggerFrame";
import { useTriggerActions } from "../triggers/TriggersLayout";
import { dateText, runShape } from "../triggers/format";
import { useDelayed } from "../triggers/useDelayed";
import { useNow } from "../triggers/useNow";
import { ScheduleForm } from "./ScheduleForm";
import { agentOf, boundProject, projectTitle, statusLine, timeWords } from "./model";

export default function ScheduleDetail() {
  const { name } = useParams({ strict: false });
  const q = useSchedule(name);
  const slow = useDelayed(q.isLoading);
  if (q.data) return <ScheduleBody key={q.data.name} s={q.data} />;
  if (q.error) {
    const missing = isApiError(q.error) && q.error.code === "not_found";
    return (
      <>
        <PaneHeader title="Schedule" />
        <div className="trg-detail">
          <ErrorState
            what={
              missing
                ? "This schedule does not exist"
                : "The schedule did not load"
            }
            error={q.error}
            onRetry={() => void q.refetch()}
          />
        </div>
      </>
    );
  }
  return (
    <>
      <PaneHeader title="Schedule" />
      <div className="trg-detail">
        {slow ? (
          <ListSkeleton rows={5} />
        ) : (
          <p className="visually-hidden">Loading the schedule.</p>
        )}
      </div>
    </>
  );
}

function ScheduleBody({ s }: { s: Schedule }) {
  const now = useNow();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const snackbar = useSnackbar();
  const { startCreate } = useTriggerActions();
  const canPut = useCan("schedule_put");
  const canDelete = useCan("schedule_delete");
  const canPause = useCan("schedule_set_paused");
  const canRun = useCan("schedule_run");
  const schema = useSpecSchema("schedules").data ?? null;
  const put = usePutSchedule(s.name);
  const pause = useSetSchedulePaused(s.name);
  const run = useRunScheduleNow(s.name);
  const del = useDeleteSchedule(s.name);
  const { projects, chosen } = useProjects();
  const project = projectTitle(boundProject(s, chosen), projects);
  const [toggling, setToggling] = useState<boolean | null>(null);

  const editable = s.managedBy.writable && canPut;
  const failed = s.lastRun?.state === "failed";
  const lastFailure = failed
    ? "The last run failed. Open it to see why."
    : null;

  const toggle = async (on: boolean) => {
    setToggling(on);
    try {
      await pause.mutateAsync(!on);
      snackbar.show({ message: on ? "Resumed" : "Paused" });
    } catch (e) {
      snackbar.show({
        message: `Could not ${on ? "resume" : "pause"} it. ${e instanceof Error ? e.message : ""}`,
      });
    } finally {
      setToggling(null);
    }
  };

  const runNow = async () => {
    try {
      const r = await run.mutateAsync();
      snackbar.show({
        message: `Run started in ${project}`,
        action: r.sessionId
          ? {
              label: "Open session",
              onClick: () => void navigate({ to: `/agents/${r.sessionId}` }),
            }
          : undefined,
      });
    } catch (e) {
      snackbar.show({
        message: `Could not start a run. ${e instanceof Error ? e.message : ""}`,
      });
    }
  };

  const mayChangeState = canPause && s.managedBy.writable;

  return (
    <TriggerFrame
      base="/schedules"
      singular="schedule"
      title={s.name}
      status={statusLine(s, now)}
      shape={s.lastRun ? runShape(s.lastRun.state) : "queued"}
      lastFailure={lastFailure}
      managedBy={s.managedBy}
      canCreate={canPut}
      canDelete={canDelete}
      onCopy={() => startCreate({ name: s.name, spec: s.spec })}
      version={s.version}
      onDelete={(v) => del.mutateAsync(v)}
      deleteWhat={
        <>
          <p>
            Deleting <Isolate>{s.name}</Isolate> stops it starting <Isolate>{agentOf(s) || "agent"}</Isolate> runs:{" "}
            {timeWords(s.cron).toLowerCase()}, {s.timeZone}.
          </p>
          <p>Runs it already started keep going.</p>
        </>
      }
      actions={
        <>
          {canRun && (
            <Button
              variant="tonal"
              icon="play_arrow"
              onClick={() => void runNow()}
              disabled={run.isPending}
            >
              Run now
            </Button>
          )}
          <Switch
            label={(toggling ?? !s.paused) ? "On" : "Paused"}
            checked={toggling ?? !s.paused}
            disabled={!mayChangeState || toggling !== null}
            onChange={(on) => void toggle(on)}
          />
        </>
      }
    >
      <p className="type-body-medium trg-muted">
        Project: <span>{project}</span>
      </p>
      {editable ? (
        s.lastRun && (
          <p className="type-body-medium trg-muted">
            Last run: {s.lastRun.state},{" "}
            {dateText(Date.parse(s.lastRun.at), s.timeZone, now)}.
          </p>
        )
      ) : (
        <section className="trg-section" aria-labelledby="sc-when">
          <h2 id="sc-when" className="type-title-small">
            What starts it
          </h2>
          <p className="type-body-medium" data-testid="when-words">
            {timeWords(s.cron)}, {s.timeZone}
          </p>
          <p className="type-body-medium trg-muted">
            Cron <code>{s.cron}</code>
          </p>
          <h3 className="type-title-small">Next runs</h3>
          {s.nextRuns.length > 0 ? (
            <ol
              className="trg-next type-body-medium"
              data-testid="schedule-next-runs"
            >
              {s.nextRuns.map((t) => (
                <li key={t}>{dateText(Date.parse(t), s.timeZone, now)}</li>
              ))}
            </ol>
          ) : (
            <p className="type-body-medium trg-muted">
              {s.paused
                ? "It is paused, so nothing is planned."
                : "No day matches, so it never runs."}
            </p>
          )}
          {s.lastRun && (
            <p className="type-body-medium trg-muted">
              Last run: {s.lastRun.state},{" "}
              {dateText(Date.parse(s.lastRun.at), s.timeZone, now)}.
            </p>
          )}
        </section>
      )}

      <section className="trg-section" aria-labelledby="sc-edit">
        <h2 id="sc-edit" className="type-title-small">
          {editable ? "Settings" : "Properties"}
        </h2>
        {editable ? (
          <SpecEditor
            kind="Schedule"
            name={s.name}
            spec={s.spec}
            version={s.version}
            schema={schema}
            readOnly={false}
            save={async (spec, version) => {
              const r = await put.mutateAsync({ spec, version });
              return { spec: r.spec, version: r.version };
            }}
            onConflict={(current) => {
              if (current) {
                qc.setQueryData(keys.schedule(s.name), current);
                qc.setQueryData<Schedule[]>(keys.schedules, (l) =>
                  l?.map((x) =>
                    x.name === s.name ? (current as Schedule) : x,
                  ),
                );
              }
            }}
          >
            <ScheduleForm />
          </SpecEditor>
        ) : (
          <>
            {s.managedBy.writable && (
              <p className="type-body-medium trg-muted">
                Your login may look at this schedule, not change it.
              </p>
            )}
            <SpecList spec={s.spec} />
          </>
        )}
      </section>
    </TriggerFrame>
  );
}
