import { useState } from "react";
import { ALERT_KINDS, isApiError, useAlertSettings, useCan, useSystem, usePutAlertSettings } from "@/api";
import type { AlertSettings } from "@/api";
import { Page } from "@/app/Page";
import { MatrixNotConnected, QueryGate } from "@/app/LoadProblem";
import { Button, Checkbox, Switch, TextField, useSnackbar } from "@/ui";
import "./settings.css";

const KIND_WORDS: Record<string, string> = {
  push_held: "A change waits for you to approve its push",
  approval: "An agent asks to use a tool",
  question: "An agent asks you a question",
  run_failed: "A run failed",
  stop_unconfirmed: "A run was cancelled but kagent did not confirm that it stopped",
  kagent_away: "kagent cannot be reached",
};

const zone = (): string => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

export default function Alerts() {
  const system = useSystem();
  const off = system.data?.features?.alerts === false;
  const q = useAlertSettings(!off);
  return (
    <Page title="Alerts" subtitle="When a Matrix message tells you that something needs you">
      {off && <MatrixNotConnected onCheck={() => void system.refetch()} />}
      {!off && q.data === undefined && (
        <QueryGate query={q} matrix what="The alert settings did not load" works="The rest of Settings still works.">
          {() => null}
        </QueryGate>
      )}
      {q.data && <Form key={JSON.stringify(q.data)} initial={q.data} />}
    </Page>
  );
}

function Form({ initial }: { initial: AlertSettings }) {
  const can = useCan("alert_settings_put");
  const put = usePutAlertSettings();
  const snackbar = useSnackbar();
  const [s, setS] = useState<AlertSettings>(initial);
  const [quiet, setQuiet] = useState(Boolean(initial.quietFrom && initial.quietTo));
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [failure, setFailure] = useState<string | null>(null);
  const dirty = JSON.stringify(s) !== JSON.stringify(initial) || quiet !== Boolean(initial.quietFrom && initial.quietTo);
  const off = !can || put.isPending;

  const save = () => {
    setErrors({});
    setFailure(null);
    const next: AlertSettings = { ...s };
    if (quiet) next.timeZone = s.timeZone || zone();
    else {
      delete next.quietFrom;
      delete next.quietTo;
      delete next.timeZone;
    }
    put.mutate(next, {
      onSuccess: () => snackbar.show({ message: "Saved" }),
      onError: (e) => {
        if (isApiError(e) && e.fields.length > 0) setErrors(Object.fromEntries(e.fields.map((f) => [f.path, f.message])));
        setFailure(e.message);
      },
    });
  };

  return (
    <div className="alerts">
      {!can && <p className="type-body-medium" role="note">You can look at these settings but not change them.</p>}
      <Switch label="Send me a Matrix message when something needs me" checked={s.enabled} disabled={off} onChange={(enabled) => setS({ ...s, enabled })} />
      <fieldset className="alerts__group" disabled={!s.enabled || off}>
        <legend className="type-title-small">Tell me when</legend>
        {ALERT_KINDS.map((k) => (
          <Checkbox
            key={k}
            label={KIND_WORDS[k] ?? k}
            checked={s.kinds.includes(k)}
            disabled={!s.enabled || off}
            onChange={(on) => setS({ ...s, kinds: on ? [...s.kinds, k] : s.kinds.filter((x) => x !== k) })}
          />
        ))}
        {errors.kinds && <p className="field__error type-body-medium">{errors.kinds}</p>}
      </fieldset>
      <div className="alerts__pair">
        <MinutesField label="Wait before the first message" helper="Things that need you in this time come in one message." seconds={s.delaySeconds} disabled={off} error={errors.delay_seconds} onChange={(delaySeconds) => setS({ ...s, delaySeconds })} />
        <MinutesField label="Pause between messages" helper="At least this long between two messages." seconds={s.pauseSeconds} disabled={off} error={errors.pause_seconds} onChange={(pauseSeconds) => setS({ ...s, pauseSeconds })} />
      </div>
      <Switch label="Quiet hours: no messages at night" checked={quiet} disabled={off} onChange={(on) => { setQuiet(on); if (on) setS({ ...s, quietFrom: s.quietFrom ?? "22:00", quietTo: s.quietTo ?? "07:00", timeZone: s.timeZone ?? zone() }); }} />
      {quiet && (
        <div className="alerts__quiet">
          <TextField label="From" type="time" value={s.quietFrom ?? ""} disabled={off} error={errors.quiet_from} onChange={(e) => setS({ ...s, quietFrom: e.target.value })} />
          <TextField label="Until" type="time" value={s.quietTo ?? ""} disabled={off} error={errors.quiet_to} onChange={(e) => setS({ ...s, quietTo: e.target.value })} />
          <p className="type-body-small alerts__hint">An end before the start means over midnight.</p>
          <div className="alerts__zone">
            <TextField label="Time zone" value={s.timeZone ?? ""} autoCapitalize="off" spellCheck={false} disabled={off} error={errors.time_zone} helper="For example Europe/Berlin." onChange={(e) => setS({ ...s, timeZone: e.target.value })} />
          </div>
        </div>
      )}
      {failure && !Object.keys(errors).length && <p className="field__error type-body-medium" role="alert">{failure}</p>}
      {can && (
        <div className="page__actions">
          <Button variant="text" size="medium" disabled={!dirty || put.isPending} onClick={() => { setS(initial); setQuiet(Boolean(initial.quietFrom && initial.quietTo)); setErrors({}); }}>
            Discard
          </Button>
          <Button variant="filled" size="medium" disabled={!dirty || put.isPending} disabledInteractive onClick={save}>
            Save
          </Button>
        </div>
      )}
    </div>
  );
}

const MAX_SECONDS = 86400;

/** The API keeps seconds. A value that is not whole minutes shows as a decimal and stays as it is until the person types. */
function MinutesField({ label, helper, seconds, disabled, error, onChange }: { label: string; helper: string; seconds: number; disabled: boolean; error?: string; onChange: (seconds: number) => void }) {
  return (
    <TextField
      label={label}
      helper={error ? undefined : `${helper} In minutes.`}
      type="number"
      inputMode="decimal"
      min={0}
      max={MAX_SECONDS / 60}
      step="any"
      value={Math.round((seconds / 60) * 100) / 100}
      disabled={disabled}
      error={error}
      onChange={(e) => onChange(Math.max(0, Math.min(MAX_SECONDS, Math.round((Number(e.target.value) || 0) * 60))))}
    />
  );
}
