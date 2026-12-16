import { useQueryClient } from "@tanstack/react-query";
import { useParams } from "@tanstack/react-router";
import { isApiError, keys, useDeleteSchedule, useRunScheduleNow, useSchedule, useScheduleRuns, useSetScheduleEnabled, useUpdateSchedule } from "@/api";
import type { Schedule } from "@/api";
import { PaneHeader } from "@/app/PaneHeader";
import { TextField } from "@/ui";
import { AgentSelect } from "../triggers/AgentSelect";
import { PromptField } from "../triggers/PromptField";
import { RunsList } from "../triggers/RunsList";
import { ErrorState, ListSkeleton } from "../triggers/States";
import { TriggerFrame } from "../triggers/TriggerFrame";
import { useTriggerActions } from "../triggers/TriggersLayout";
import { countText, failed, parseCount, runShape } from "../triggers/format";
import { useDelayed } from "../triggers/useDelayed";
import { useEditable } from "../triggers/useEditable";
import { useNow } from "../triggers/useNow";
import { ScheduleWhen } from "./ScheduleWhen";
import { SCHEDULE_VARIABLES, formOf, inputOf, statusLine, timeWords, validate } from "./form";
import type { ScheduleForm } from "./form";

export default function ScheduleDetail() {
  const { id } = useParams({ strict: false });
  const q = useSchedule(id);
  const slow = useDelayed(q.isLoading);
  if (q.data) return <ScheduleBody key={q.data.id} s={q.data} />;
  if (q.error) {
    const missing = isApiError(q.error) && q.error.code === "not_found";
    return (
      <>
        <PaneHeader title="Schedule" />
        <div className="trg-detail">
          <ErrorState what={missing ? "This schedule does not exist" : "The schedule did not load"} error={q.error} onRetry={() => void q.refetch()} />
        </div>
      </>
    );
  }
  return (
    <>
      <PaneHeader title="Schedule" />
      <div className="trg-detail">{slow ? <ListSkeleton rows={5} /> : <p className="visually-hidden">Loading the schedule.</p>}</div>
    </>
  );
}

function ScheduleBody({ s }: { s: Schedule }) {
  const now = useNow();
  const qc = useQueryClient();
  const { startCreate } = useTriggerActions();
  const runs = useScheduleRuns(s.id);
  const update = useUpdateSchedule(s.id);
  const setEnabled = useSetScheduleEnabled(s.id);
  const runNow = useRunScheduleNow(s.id);
  const del = useDeleteSchedule(s.id);

  const editable = useEditable<ScheduleForm>(formOf(s), s.version);
  const f = editable.value;
  const errors = validate(f);
  const shown = (k: keyof ScheduleForm) => (editable.changed.includes(k) ? errors[k] : undefined);
  const variables = [...new Set([...SCHEDULE_VARIABLES, ...s.variables])];
  const lastFailure = s.lastRun && failed(s.lastRun) ? (s.lastRun.message ?? "It did not say why.") : null;

  return (
    <TriggerFrame
      base="/schedules"
      singular="schedule"
      title={s.name}
      status={statusLine(s, now)}
      shape={s.lastRun ? runShape(s.lastRun.state) : "queued"}
      lastFailure={lastFailure}
      enabled={s.enabled}
      onToggle={(on) => setEnabled.mutateAsync(on)}
      onRunNow={() => runNow.mutateAsync()}
      onDuplicate={() => startCreate({ ...f, enabled: false, name: `${s.name} copy` })}
      onDelete={() => del.mutateAsync()}
      deleteWhat={
        <>
          <p>
            Deleting {s.name} stops it starting {s.agent} runs: {timeWords(s.cron).toLowerCase()}, {s.timezone}.
          </p>
          <p>Runs it already started keep going.</p>
        </>
      }
      editable={editable}
      theirsChangedBy={s.changedBy}
      save={() => update.mutateAsync(inputOf(f, s.enabled, editable.baseVersion))}
      onConflict={(current) => qc.setQueryData(keys.schedule(s.id), current)}
      blockedReason={Object.keys(errors).length > 0 ? "Fix the fields marked with an error first." : undefined}
    >
      <section className="trg-section" aria-labelledby="sc-when">
        <h2 id="sc-when" className="type-title-medium">
          What starts it
        </h2>
        <ScheduleWhen
          cron={f.cron}
          timezone={f.timezone}
          onCron={(cron) => editable.set({ cron })}
          onTimezone={(timezone) => editable.set({ timezone })}
          cronError={errors.cron}
          timezoneError={errors.timezone}
          now={now}
        />
      </section>

      <section className="trg-section" aria-labelledby="sc-prompt">
        <h2 id="sc-prompt" className="type-title-medium">
          Prompt
        </h2>
        <PromptField
          value={f.prompt}
          onChange={(v) => editable.set({ prompt: v })}
          variables={variables}
          hideLabel
          variablesHelp="They are filled in when the run starts."
          error={shown("prompt")}
        />
      </section>

      <section className="trg-section" aria-labelledby="sc-agent">
        <h2 id="sc-agent" className="type-title-medium">
          Agent and limits
        </h2>
        <TextField label="Name" value={f.name} onChange={(e) => editable.set({ name: e.target.value })} error={shown("name")} autoComplete="off" />
        <AgentSelect value={f.agent} onChange={(v) => editable.set({ agent: v })} error={shown("agent")} />
        <TextField
          label="Runs at the same time"
          type="number"
          inputMode="numeric"
          min={1}
          value={countText(f.maxConcurrent)}
          onChange={(e) => editable.set({ maxConcurrent: parseCount(e.target.value) })}
          error={shown("maxConcurrent")}
          helper="How many runs of this schedule may go on at once."
        />
      </section>

      <section className="trg-section" aria-labelledby="sc-runs">
        <h2 id="sc-runs" className="type-title-medium">
          Recent runs
        </h2>
        <RunsList runs={runs.data} loading={runs.isLoading} error={runs.error} onRetry={() => void runs.refetch()} now={now} />
      </section>
    </TriggerFrame>
  );
}
