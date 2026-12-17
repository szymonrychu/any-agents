import { AgentSelect } from "../triggers/AgentSelect";
import { BoundSelect, BoundText } from "../triggers/FormBits";
import { PromptField } from "../triggers/PromptField";
import { getAt, useForm } from "../settings/form/context";
import { useNow } from "../triggers/useNow";
import { ScheduleWhen } from "./ScheduleWhen";
import { parseCron, isValidTimeZone } from "../triggers/cron";

const text = (v: unknown, fallback = "") => (typeof v === "string" ? v : fallback);

export function ScheduleForm() {
  const f = useForm();
  const now = useNow();
  const cron = text(getAt(f.js, ["spec", "schedule"]));
  const zone = text(getAt(f.js, ["spec", "timeZone"]), "UTC");
  const cronCheck = parseCron(cron);
  return (
    <>
      <div className="form__group" role="group" aria-label="When">
        <h3 className="type-title-medium">When</h3>
        <ScheduleWhen
          cron={cron}
          timezone={zone}
          onCron={(c) => f.ops.set(["spec", "schedule"], c, "f:cron")}
          onTimezone={(z) => f.ops.set(["spec", "timeZone"], z, "f:tz")}
          cronError={cronCheck.ok ? undefined : cronCheck.error}
          timezoneError={isValidTimeZone(zone) ? undefined : "This is not a time zone the browser knows. Use a name like Europe/Berlin."}
          now={now}
        />
        <BoundSelect
          path={["spec", "overlap"]}
          label="When the last run is still going"
          options={[
            { value: "Skip", label: "Skip this time" },
            { value: "Queue", label: "Queue it behind" },
          ]}
        />
        <BoundSelect
          path={["spec", "missed"]}
          label="After downtime"
          options={[
            { value: "RunOnce", label: "Run once to catch up" },
            { value: "Skip", label: "Skip what was missed" },
          ]}
        />
      </div>
      <div className="form__group" role="group" aria-label="What it does">
        <h3 className="type-title-medium">What it does</h3>
        <AgentSelect value={text(getAt(f.js, ["spec", "agent"]))} onChange={(v) => f.ops.set(["spec", "agent"], v)} disabled={f.readOnly} error={f.problems.get("spec.agent")?.[0]} />
        <PromptField label="Prompt" value={text(getAt(f.js, ["spec", "prompt"]))} onChange={(v) => f.ops.set(["spec", "prompt"], v, "f:prompt")} variables={[]} variablesHelp="The first message of every run. It has no variables." error={f.problems.get("spec.prompt")?.[0]} disabled={f.readOnly} />
        <BoundText path={["spec", "policyRef", "name"]} label="Run policy" helper="Which RunPolicy limits the runs. Empty uses the defaults of the service." />
      </div>
    </>
  );
}
