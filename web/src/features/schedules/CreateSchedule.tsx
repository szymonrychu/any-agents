import { useState } from "react";
import { useAgents, useCreateSchedule } from "@/api";
import { TextField } from "@/ui";
import { AgentSelect } from "../triggers/AgentSelect";
import { CreateDialogFrame } from "../triggers/CreateDialog";
import { PromptField } from "../triggers/PromptField";
import type { CreateDialogProps } from "../triggers/TriggersLayout";
import { useNow } from "../triggers/useNow";
import { SCHEDULE_VARIABLES, browserZone, inputOf, validate } from "./form";
import type { ScheduleForm } from "./form";
import { ScheduleWhen } from "./ScheduleWhen";

export type ScheduleDraft = Partial<ScheduleForm> & { enabled?: boolean };

const empty = (): ScheduleForm => ({ name: "", cron: "0 6 * * *", timezone: browserZone(), agent: "", prompt: "", maxConcurrent: 1 });

export function CreateSchedule({ initial, onClose, onCreated }: CreateDialogProps<ScheduleDraft>) {
  const now = useNow();
  const agents = useAgents();
  const create = useCreateSchedule();
  const [form, setForm] = useState<ScheduleForm>(() => ({ ...empty(), ...initial }));
  const [attempted, setAttempted] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const set = (patch: Partial<ScheduleForm>) => setForm((f) => ({ ...f, ...patch }));

  const agent = form.agent || agents.data?.find((a) => a.ready)?.name || "";
  const value = { ...form, agent };
  const errors = validate(value);
  const shown = (k: keyof ScheduleForm) => (attempted ? errors[k] : undefined);

  const submit = async () => {
    setAttempted(true);
    setError(null);
    if (Object.keys(errors).length > 0) return;
    try {
      const s = await create.mutateAsync(inputOf(value, initial?.enabled ?? true));
      onCreated(s.id);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Something went wrong.");
    }
  };

  return (
    <CreateDialogFrame
      title={initial ? "Duplicate schedule" : "New schedule"}
      submitLabel="Create schedule"
      dirty={form.name !== "" || form.prompt !== "" || initial !== undefined}
      busy={create.isPending}
      error={error}
      onSubmit={() => void submit()}
      onClose={onClose}
    >
      {initial?.enabled === false && <p className="type-body-medium trg-muted">The copy starts off, so it does not run twice. Turn it on when it is ready.</p>}
      <TextField label="Name" value={form.name} onChange={(e) => set({ name: e.target.value })} error={shown("name")} autoComplete="off" />
      <ScheduleWhen
        cron={form.cron}
        timezone={form.timezone}
        onCron={(cron) => set({ cron })}
        onTimezone={(timezone) => set({ timezone })}
        cronError={errors.cron}
        timezoneError={errors.timezone}
        now={now}
      />
      <AgentSelect value={agent} onChange={(v) => set({ agent: v })} error={shown("agent")} />
      <PromptField
        value={form.prompt}
        onChange={(v) => set({ prompt: v })}
        variables={SCHEDULE_VARIABLES}
        variablesHelp="They are filled in when the run starts."
        error={shown("prompt")}
      />
    </CreateDialogFrame>
  );
}
