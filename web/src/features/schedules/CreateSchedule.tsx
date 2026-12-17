import { useState } from "react";
import { isApiError, useAgents, useCreateSchedule, useSchedules } from "@/api";
import { TextField } from "@/ui";
import { AgentSelect } from "../triggers/AgentSelect";
import { CreateDialogFrame } from "../triggers/CreateDialog";
import { PromptField } from "../triggers/PromptField";
import type { CreateDialogProps } from "../triggers/TriggersLayout";
import { NAME_RULE, copyName } from "../triggers/specdoc";
import { useNow } from "../triggers/useNow";
import { ScheduleWhen } from "./ScheduleWhen";
import { copiedSpec, emptyDraft, newScheduleSpec, validateDraft } from "./model";
import type { ScheduleDraft } from "./model";

/** Set for "Copy as new": the spec of the schedule to copy. */
export interface ScheduleCopy {
  name: string;
  spec: Record<string, unknown>;
}

export function CreateSchedule({ initial, onClose, onCreated }: CreateDialogProps<ScheduleCopy>) {
  const now = useNow();
  const agents = useAgents();
  const taken = useSchedules().data?.map((s) => s.name) ?? [];
  const create = useCreateSchedule();
  const [d, setD] = useState<ScheduleDraft>(() => ({ ...emptyDraft(), ...(initial ? { name: copyName(initial.name, taken) } : {}) }));
  const [attempted, setAttempted] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const set = (patch: Partial<ScheduleDraft>) => setD((x) => ({ ...x, ...patch }));

  const agent = d.agent || agents.data?.find((a) => a.ready)?.name || "";
  const value = { ...d, agent };
  const errors: Record<string, string | undefined> = initial ? (NAME_RULE.test(d.name) ? {} : { name: "Use lower case letters, digits and hyphens, such as weekly-review." }) : validateDraft(value);
  const shown = (k: keyof ScheduleDraft) => (attempted ? errors[k] : undefined);

  const submit = async () => {
    setAttempted(true);
    setError(null);
    if (Object.keys(errors).length > 0) return;
    try {
      const s = await create.mutateAsync({ name: d.name, spec: initial ? copiedSpec(initial.spec) : newScheduleSpec(value) });
      onCreated(s.name);
    } catch (e) {
      setError(isApiError(e) && e.code === "conflict" ? "A schedule with this name exists. Pick another name." : e instanceof Error ? e.message : "Something went wrong.");
    }
  };

  const nameField = <TextField label="Name" value={d.name} onChange={(e) => set({ name: e.target.value })} error={shown("name")} autoComplete="off" autoCapitalize="off" spellCheck={false} />;

  if (initial) {
    return (
      <CreateDialogFrame title="Copy as new schedule" submitLabel="Create schedule" dirty busy={create.isPending} error={error} onSubmit={() => void submit()} onClose={onClose}>
        <p className="type-body-medium trg-muted">The copy has everything of {initial.name} and starts paused, so the two do not both run. Resume it when it is ready.</p>
        {nameField}
      </CreateDialogFrame>
    );
  }

  return (
    <CreateDialogFrame title="New schedule" submitLabel="Create schedule" dirty={d.name !== "" || d.prompt !== ""} busy={create.isPending} error={error} onSubmit={() => void submit()} onClose={onClose}>
      {nameField}
      <ScheduleWhen cron={d.cron} timezone={d.timeZone} onCron={(cron) => set({ cron })} onTimezone={(timeZone) => set({ timeZone })} cronError={errors.cron} timezoneError={errors.timeZone} now={now} />
      <AgentSelect value={agent} onChange={(v) => set({ agent: v })} error={shown("agent")} />
      <PromptField label="Prompt" value={d.prompt} onChange={(v) => set({ prompt: v })} variables={[]} variablesHelp="The first message of every run." error={shown("prompt")} />
    </CreateDialogFrame>
  );
}
