import { useEffect, useId, useMemo, useState } from "react";
import { useSchedulePreview } from "@/api";
import { Button, Select, TextField } from "@/ui";
import { DEFAULT_BUILDER, HOUR_STEPS, WEEKDAY_NAMES, WEEK_ORDER, clock, describe, describeCron, fromCron, toCron } from "../triggers/builder";
import type { Builder, BuilderKind } from "../triggers/builder";
import { nextRuns, parseCron } from "../triggers/cron";
import { dateText } from "../triggers/format";

export interface ScheduleWhenProps {
  cron: string;
  timezone: string;
  onCron: (cron: string) => void;
  onTimezone: (tz: string) => void;
  cronError?: string;
  timezoneError?: string;
  now: number;
}

const KINDS: { value: BuilderKind; label: string }[] = [
  { value: "daily", label: "Every day" },
  { value: "weekdays", label: "Weekdays" },
  { value: "weekly", label: "Every week on" },
  { value: "monthly", label: "Every month on" },
  { value: "hours", label: "Every few hours" },
];

const range = (n: number, from = 0) => Array.from({ length: n }, (_, i) => i + from);
const DOM_OPTIONS = range(31, 1).map((d) => ({ value: String(d), label: `Day ${d}` }));
const HOUR_OPTIONS = HOUR_STEPS.map((n) => ({ value: String(n), label: n === 1 ? "Every hour" : `Every ${n} hours` }));

function minuteOptions(current: number) {
  const list = range(12).map((i) => i * 5);
  if (!list.includes(current)) list.push(current);
  return list.sort((a, b) => a - b).map((m) => ({ value: String(m), label: `${String(m).padStart(2, "0")} minutes past` }));
}

let zones: string[] | null = null;
function timeZones(): string[] {
  if (zones) return zones;
  const list = (Intl as unknown as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.("timeZone") ?? [];
  zones = list.includes("UTC") ? list : [...list, "UTC"];
  return zones;
}

/** The value after it has stopped changing for `ms`. */
function useSettled<T>(value: T, ms: number): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms);
    return () => clearTimeout(t);
  }, [value, ms]);
  return v;
}

const DAY_ID = "trg-days-error";

/** Seven round toggles in one row. The last chosen day stays and says why, so a weekly schedule always has a day. */
function DayToggles({ days, onChange }: { days: readonly number[]; onChange: (days: number[]) => void }) {
  const [none, setNone] = useState(false);
  return (
    <fieldset className="trg-days">
      <legend className="type-label-large trg-muted">Days of the week</legend>
      <div className="trg-days__row">
        {WEEK_ORDER.map((d) => {
          const on = days.includes(d);
          return (
            <button
              key={d}
              type="button"
              className="trg-day type-label-large"
              aria-pressed={on}
              aria-describedby={none ? DAY_ID : undefined}
              onClick={() => {
                if (on && days.length === 1) {
                  setNone(true);
                  return;
                }
                setNone(false);
                onChange(on ? days.filter((x) => x !== d) : [...days, d]);
              }}
            >
              {WEEKDAY_NAMES[d]!.slice(0, 3)}
            </button>
          );
        })}
      </div>
      {none && (
        <p id={DAY_ID} className="type-body-small trg-unknown" role="status">
          Choose at least one day
        </p>
      )}
    </fieldset>
  );
}

/**
 * When a schedule runs: the plain-language builder and the cron text side by side, always in sync, the time zone
 * and the next three runs as the server works them out (daylight saving included). A cron the builder cannot show stays as text.
 */
export function ScheduleWhen({ cron, timezone, onCron, onTimezone, cronError, timezoneError, now }: ScheduleWhenProps) {
  const listId = useId();
  const builder = useMemo(() => fromCron(cron), [cron]);
  const patch = (p: Partial<Builder>) => builder && onCron(toCron({ ...builder, ...p }));
  const valid = parseCron(cron).ok && !timezoneError;
  const text = useSettled(cron.trim().replace(/\s+/g, " "), 400);
  const zone = useSettled(timezone, 400);
  const preview = useSchedulePreview(text, zone, valid && text === cron.trim().replace(/\s+/g, " ") && zone === timezone);
  const local = useMemo(() => (valid ? nextRuns(cron, timezone, now, 3) : []), [valid, cron, timezone, now]);
  const runs = preview.data && preview.data.length > 0 ? preview.data.map((s) => Date.parse(s)) : preview.isError || preview.isPending ? local : [];

  return (
    <div className="trg-when-wrap">
      <div className="trg-when">
        <div className="trg-when__col">
          {builder ? (
            <>
              <Select label="Repeats" value={builder.kind} onChange={(v) => patch({ kind: v as BuilderKind })} options={KINDS} />
              {builder.kind === "weekly" && (
                <DayToggles
                  days={builder.days}
                  onChange={(days) => patch({ days })}
                />
              )}
              {builder.kind === "monthly" && (
                <Select
                  label="Day of the month"
                  value={String(builder.dom)}
                  onChange={(v) => patch({ dom: Number(v) })}
                  options={DOM_OPTIONS}
                  helper={builder.dom > 28 ? "Months without that day are skipped." : undefined}
                />
              )}
              {builder.kind === "hours" ? (
                <>
                  <Select label="Every" value={String(builder.every)} onChange={(v) => patch({ every: Number(v) })} options={HOUR_OPTIONS} />
                  <Select label="At" value={String(builder.minute)} onChange={(v) => patch({ minute: Number(v) })} options={minuteOptions(builder.minute)} />
                </>
              ) : (
                <TextField
                  label="At"
                  type="time"
                  value={clock(builder.hour, builder.minute)}
                  onChange={(e) => {
                    const m = /^(\d{2}):(\d{2})$/.exec(e.target.value);
                    if (m) patch({ hour: Number(m[1]), minute: Number(m[2]) });
                  }}
                />
              )}
            </>
          ) : (
            <div className="trg-note" data-testid="builder-note">
              <p className="type-body-medium">{parseCron(cron).ok ? `${describeCron(cron) ?? "It runs at the times listed below"}. ` : "This is not a cron text yet. "}The builder shows simple schedules, so this one stays as text.</p>
              <Button variant="text" onClick={() => onCron(toCron(DEFAULT_BUILDER))}>
                Start again with the builder
              </Button>
            </div>
          )}
        </div>
        <div className="trg-when__col">
          <TextField
            label="Cron"
            value={cron}
            onChange={(e) => onCron(e.target.value)}
            error={cronError}
            helper="Minute, hour, day of month, month, day of week"
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            className="trg-mono"
          />
          <TextField
            label="Time zone"
            list={listId}
            value={timezone}
            onChange={(e) => onTimezone(e.target.value)}
            error={timezoneError}
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
          />
          <datalist id={listId}>
            {timeZones().map((z) => (
              <option key={z} value={z} />
            ))}
          </datalist>
        </div>
      </div>

      <p className="type-title-small trg-when__words" data-testid="when-words">
        {builder ? describe(builder) : parseCron(cron).ok ? (describeCron(cron) ?? `Cron ${cron.trim()}`) : "Not a cron text yet"}
        {timezoneError ? "" : `, ${timezone}`}
      </p>
      <div>
        <h3 className="type-title-small">Next three runs</h3>
        {runs.length > 0 ? (
          <ol className="trg-next type-body-medium" data-testid="next-runs" aria-label="Next three runs">
            {runs.map((t) => (
              <li key={t}>{dateText(t, timezone, now)}</li>
            ))}
          </ol>
        ) : (
          <p className="type-body-medium trg-muted" data-testid="next-runs-none">
            {valid ? "No day matches, so it never runs." : "They show once the cron and the time zone are valid."}
          </p>
        )}
      </div>
    </div>
  );
}
