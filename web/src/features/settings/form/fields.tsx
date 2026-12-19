import { stringify } from "yaml";
import { useEffect, useId, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Button, ButtonGroup, IconButton, Select, Switch, TextArea, TextField } from "@/ui";
import type { ExposedSecret } from "@/api";
import { emptyValue } from "../model/template";
import { matchesBranch } from "../model/schema";
import type { FieldDesc } from "../model/schema";
import { pathText } from "../model/path";
import type { Path } from "../model/path";
import { getAt, isPresent, useForm } from "./context";
import { FieldView } from "./FieldGroup";

const keyOf = (path: Path): string => `f:${pathText(path)}`;

export function useProblems(path: Path): readonly string[] {
  return useForm().problems.get(pathText(path)) ?? [];
}

/** The last word of the help sentence and the More button never part, so "More" stays on the line of the text. */
function HelpWithMore({ help, more, path, id, open, onToggle }: { help: string; more: string; path: string; id: string; open: boolean; onToggle: () => void }) {
  const cut = help.lastIndexOf(" ");
  const button = (
    <button type="button" className="field__more" aria-expanded={open} aria-controls={id} onClick={onToggle}>
      {open ? "Less" : "More"}
    </button>
  );
  return (
    <>
      {help.slice(0, cut + 1)}
      <span className="field__tail">
        {help.slice(cut + 1)} {button}
      </span>
      {open && (
        <span id={id} className="field__morebody">
          {" "}
          {more} <code className="field__path">{path}</code>
        </span>
      )}
    </>
  );
}

const STOP = new Set(["is", "are", "the", "a", "an", "or", "and", "of", "to", "for", "this", "one", "choose", "pick"]);
const words = (t: string): string[] => t.toLowerCase().match(/[a-z0-9]+/g) ?? [];

/** A help sentence that only says the label and its options again says nothing. */
export function repeatsLabel(help: string, title: string, options: readonly string[]): boolean {
  const known = new Set([...words(title), ...options.flatMap(words)]);
  const rest = words(help).filter((w) => !STOP.has(w));
  return rest.length > 0 && rest.every((w) => known.has(w));
}

/** Support text: the help sentence, then rules and errors. The real path sits behind More, and only when there is more to say. */
export function FieldMeta({ desc, path, errors, showErrors = false, count }: { desc: FieldDesc; path: Path; errors?: readonly string[]; showErrors?: boolean; count?: number }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  const dull = desc.help !== undefined && repeatsLabel(desc.help, desc.title, desc.enum ?? []);
  const help = dull ? desc.more : desc.help;
  const more = dull ? undefined : desc.more;
  const nearMax = desc.maxItems !== undefined && count !== undefined && count >= Math.ceil(desc.maxItems * 0.8);
  return (
    <div className="field__meta type-body-small">
      {showErrors && errors?.map((e) => (
        <p key={e} className="field__error">
          {e}
        </p>
      ))}
      {help && (
        <p className="field__help">
          {more ? <HelpWithMore help={help} more={more} path={pathText(path)} id={id} open={open} onToggle={() => setOpen(!open)} /> : help}
        </p>
      )}
      {(desc.hints.length > 0 || nearMax) && (
        <ul className="field__hints">
          {desc.hints.map((h) => (
            <li key={h}>{h}</li>
          ))}
          {nearMax && <li>{count! > desc.maxItems! ? `At most ${desc.maxItems} items` : `${count} of at most ${desc.maxItems} items`}</li>}
        </ul>
      )}
    </div>
  );
}

const WIDE = /url|endpoint|host|image|command|path|origin|prompt|template|message|instruction/i;

function Frame({ desc, path, children, errors, showErrors }: { desc: FieldDesc; path: Path; children: ReactNode; errors?: readonly string[]; showErrors?: boolean }) {
  const wide = desc.kind === "text" || desc.kind === "yaml" || WIDE.test(desc.key);
  return (
    <div className={wide ? "field field--wide" : "field"} data-field={pathText(path)}>
      {children}
      <FieldMeta desc={desc} path={path} errors={errors} showErrors={showErrors} />
    </div>
  );
}

const asText = (v: unknown): string => (typeof v === "string" ? v : v === undefined || v === null ? "" : typeof v === "object" ? "" : String(v));

export function TextWidget({ desc, path, label }: { desc: FieldDesc; path: Path; label?: string }) {
  const f = useForm();
  const errors = useProblems(path);
  const value = asText(getAt(f.js, path));
  return (
    <Frame desc={desc} path={path}>
      <TextField
        label={label ?? desc.title}
        value={value}
        placeholder={desc.placeholder}
        disabled={f.readOnly}
        required={desc.required}
        autoCapitalize="off"
        autoCorrect="off"
        spellCheck={false}
        error={errors[0]}
        onChange={(e) => f.ops.set(path, e.target.value, keyOf(path))}
        onBlur={() => {
          if (value === "" && !desc.required && isPresent(f.js, path)) f.ops.remove(path);
        }}
      />
    </Frame>
  );
}

export function NumberWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const f = useForm();
  const errors = useProblems(path);
  const current = getAt(f.js, path);
  const [draft, setDraft] = useState<string | null>(null);
  const shown = draft ?? (typeof current === "number" ? String(current) : "");
  const whole = desc.type === "integer";
  const bad = draft !== null && draft !== "" && !(whole ? /^-?\d+$/ : /^-?\d*\.?\d+$/).test(draft);
  return (
    <Frame desc={desc} path={path}>
      <TextField
        label={desc.title}
        value={shown}
        placeholder={desc.placeholder}
        disabled={f.readOnly}
        required={desc.required}
        inputMode={whole ? "numeric" : "decimal"}
        className="field__number"
        error={bad ? (whole ? "Must be a whole number" : "Must be a number") : errors[0]}
        onChange={(e) => {
          const v = e.target.value;
          setDraft(v);
          if (v !== "" && (whole ? /^-?\d+$/ : /^-?\d*\.?\d+$/).test(v)) f.ops.set(path, Number(v), keyOf(path));
        }}
        onBlur={() => {
          if (draft === "" && !desc.required && isPresent(f.js, path)) f.ops.remove(path);
          setDraft(null);
        }}
      />
    </Frame>
  );
}

export function BooleanWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const f = useForm();
  const v = getAt(f.js, path);
  const on = typeof v === "boolean" ? v : desc.default === true;
  return (
    <Frame desc={desc} path={path}>
      <Switch label={desc.title} checked={on} disabled={f.readOnly} onChange={(c) => f.ops.set(path, c)} />
      {v === undefined && typeof desc.default === "boolean" && <p className="field__note type-body-small">Not set. The default is {desc.default ? "on" : "off"}.</p>}
    </Frame>
  );
}

export function EnumWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const f = useForm();
  const errors = useProblems(path);
  const value = asText(getAt(f.js, path));
  const options = desc.enum ?? [];
  const short = options.length <= 4 && options.every((o) => o.length <= 14);
  if (short) {
    return (
      <Frame desc={desc} path={path} errors={errors} showErrors>
        <div className="field__group" role="group" aria-label={desc.title}>
          <span className="field__label type-body-small">{desc.title}</span>
          <ButtonGroup label={desc.title} variant="connected" size="small">
            {options.map((o) => (
              <Button key={o} variant={o === value ? "filled" : "outlined"} toggle selected={o === value} disabled={f.readOnly} aria-current={o === value ? "true" : undefined} onClick={() => f.ops.set(path, o)}>
                {o}
              </Button>
            ))}
          </ButtonGroup>
          {value === "" && desc.placeholder && <p className="field__note type-body-small">Not set. The default is {desc.placeholder}.</p>}
        </div>
      </Frame>
    );
  }
  const known = options.includes(value) || value === "";
  return (
    <Frame desc={desc} path={path}>
      <Select
        label={desc.title}
        value={value}
        disabled={f.readOnly}
        error={errors[0]}
        helper={value === "" && desc.placeholder ? `Not set. The default is ${desc.placeholder}.` : undefined}
        options={[...(desc.required ? [] : [{ value: "", label: "Not set" }]), ...(known ? [] : [{ value, label: `${value} (not allowed)` }]), ...options.map((o) => ({ value: o, label: o }))]}
        onChange={(v) => (v === "" ? f.ops.remove(path) : f.ops.set(path, v))}
      />
    </Frame>
  );
}

export function RefWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const f = useForm();
  const errors = useProblems(path);
  const value = asText(getAt(f.js, path));
  const names = f.refNames(desc.refKind ?? "");
  const missing = value !== "" && !names.includes(value);
  const [typing, setTyping] = useState(false);
  const free = typing || missing || names.length === 0;
  return (
    <Frame desc={desc} path={path}>
      <div className="field__row">
        {free ? (
          <TextField
            label={desc.title}
            value={value}
            disabled={f.readOnly}
            required={desc.required}
            autoCapitalize="off"
            autoCorrect="off"
            spellCheck={false}
            error={errors[0]}
            helper={missing ? `No ${desc.refKind} named "${value}" yet. It can still be saved.` : undefined}
            onChange={(e) => f.ops.set(path, e.target.value, keyOf(path))}
            onBlur={() => {
              if (value === "" && !desc.required && isPresent(f.js, path)) f.ops.remove(path);
            }}
          />
        ) : (
          <Select
            label={desc.title}
            value={value}
            disabled={f.readOnly}
            error={errors[0]}
            options={[...(desc.required ? [] : [{ value: "", label: "Not set" }]), ...names.map((n) => ({ value: n, label: n }))]}
            onChange={(v) => (v === "" ? f.ops.remove(path) : f.ops.set(path, v))}
          />
        )}
        {names.length > 0 && !f.readOnly && (
          <IconButton
            icon={free ? "search" : "edit"}
            label={free ? `Pick ${desc.title} from the list` : `Type a name for ${desc.title}`}
            onClick={() => setTyping(!free)}
          />
        )}
      </div>
    </Frame>
  );
}

function PickOrType({ label, noun, value, options, disabled, required, error, onChange, onBlurEmpty }: { label: string; noun: string; value: string; options: string[]; disabled: boolean; required: boolean; error?: string; onChange: (v: string) => void; onBlurEmpty?: () => void }) {
  const missing = value !== "" && options.length > 0 && !options.includes(value);
  const [typing, setTyping] = useState(false);
  const free = typing || missing || options.length === 0;
  return (
    <div className="field__row">
      {free ? (
        <TextField
          label={label}
          value={value}
          disabled={disabled}
          required={required}
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          error={error}
          helper={missing ? `No ${noun} named "${value}" is listed. It can still be saved.` : undefined}
          onChange={(e) => onChange(e.target.value)}
          onBlur={() => {
            if (value === "") onBlurEmpty?.();
          }}
        />
      ) : (
        <Select label={label} value={value} disabled={disabled} error={error} options={[...(required ? [] : [{ value: "", label: "Not set" }]), ...options.map((n) => ({ value: n, label: n }))]} onChange={onChange} />
      )}
      {options.length > 0 && !disabled && <IconButton icon={free ? "search" : "edit"} label={free ? `Pick ${label} from the list` : `Type ${label}`} onClick={() => setTyping(!free)} />}
    </div>
  );
}

/** A Secret name and one of its keys, picked from the Secrets marked for discovery; a plain text pair when none is listed. */
export function SecretPicker({ shapes, name, secretKey, onName, onKey, onBlurEmpty, disabled = false, required = false, nameError, keyError }: {
  shapes: readonly ExposedSecret[];
  name: string;
  secretKey: string;
  onName: (v: string) => void;
  onKey: (v: string) => void;
  onBlurEmpty?: (part: "name" | "key") => void;
  disabled?: boolean;
  required?: boolean;
  nameError?: string;
  keyError?: string;
}) {
  const keys = shapes.find((s) => s.name === name)?.keys ?? [];
  return (
    <div className="field__pair">
      <PickOrType label="Secret name" noun="Secret" value={name} options={shapes.map((s) => s.name)} disabled={disabled} required={required} error={nameError} onChange={onName} onBlurEmpty={() => onBlurEmpty?.("name")} />
      <PickOrType label="Key in the secret" noun="key" value={secretKey} options={keys} disabled={disabled} required={required} error={keyError} onChange={onKey} onBlurEmpty={() => onBlurEmpty?.("key")} />
    </div>
  );
}

function SecretFields({ namePath, keyPath, nameRequired, keyRequired, listed }: { namePath: Path; keyPath: Path; nameRequired: boolean; keyRequired: boolean; listed: boolean }) {
  const f = useForm();
  const nameErrors = useProblems(namePath);
  const keyErrors = useProblems(keyPath);
  return (
    <SecretPicker
      shapes={listed ? f.secretShapes(f.namespace ?? "") : []}
      name={asText(getAt(f.js, namePath))}
      secretKey={asText(getAt(f.js, keyPath))}
      disabled={f.readOnly}
      required={nameRequired || keyRequired}
      nameError={nameErrors[0]}
      keyError={keyErrors[0]}
      onName={(v) => f.ops.set(namePath, v, keyOf(namePath))}
      onKey={(v) => f.ops.set(keyPath, v, keyOf(keyPath))}
      onBlurEmpty={(part) => {
        const p = part === "name" ? namePath : keyPath;
        if (!(part === "name" ? nameRequired : keyRequired) && isPresent(f.js, p)) f.ops.remove(p);
      }}
    />
  );
}

export function SecretRefWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const f = useForm();
  const name = (desc.children ?? []).find((c) => c.key === "name");
  const key = (desc.children ?? []).find((c) => c.key === "key");
  const other = (desc.children ?? []).filter((c) => c !== name && c !== key);
  const listed = desc.onlyType === undefined || getAt(f.js, [...path, "type"]) === desc.onlyType;
  return (
    <fieldset className="field field--group" data-field={pathText(path)}>
      <legend className="field__legend type-title-small">{desc.title}</legend>
      <p className="field__note type-body-small">Only the secret's name and key are written here. The value is never shown.</p>
      <SecretFields namePath={[...path, "name"]} keyPath={[...path, "key"]} nameRequired={Boolean(name?.required)} keyRequired={Boolean(key?.required)} listed={listed} />
      {other.map((c) => (
        <FieldView key={c.key} desc={c} path={[...path, c.key]} />
      ))}
      <FieldMeta desc={desc} path={path} />
    </fieldset>
  );
}

/** Two sibling string fields, a Secret name and the key inside it, shown as one reference. */
export function SecretPairWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const pair = desc.pairKey!;
  return (
    <fieldset className="field field--group" data-field={pathText(path)}>
      <legend className="field__legend type-title-small">{desc.title}</legend>
      <p className="field__note type-body-small">Only the secret's name and key are written here. The value is never shown.</p>
      <SecretFields namePath={path} keyPath={[...path.slice(0, -1), pair.key]} nameRequired={desc.required} keyRequired={pair.required} listed />
      <FieldMeta desc={desc} path={path} />
    </fieldset>
  );
}

function growRows(text: string): number {
  return Math.min(14, Math.max(3, text.split("\n").length + 1));
}

export function LongTextWidget({ desc, path, onFullScreen }: { desc: FieldDesc; path: Path; onFullScreen: (path: Path, title: string) => void }) {
  const f = useForm();
  const errors = useProblems(path);
  const value = asText(getAt(f.js, path));
  return (
    <Frame desc={desc} path={path}>
      <TextArea
        label={desc.title}
        value={value}
        rows={growRows(value)}
        placeholder={desc.placeholder}
        disabled={f.readOnly}
        error={errors[0]}
        className="field__text"
        onChange={(e) => f.ops.set(path, e.target.value, keyOf(path))}
        onBlur={() => {
          if (value === "" && !desc.required && isPresent(f.js, path)) f.ops.remove(path);
        }}
      />
      <div className="field__count type-body-small">
        <span aria-live="off">{value.length.toLocaleString("en")} characters, {value === "" ? 0 : value.split("\n").length} lines</span>
        <Button variant="text" size="small" onClick={() => onFullScreen(path, desc.title)}>
          Full screen editor
        </Button>
      </div>
    </Frame>
  );
}

const TITLE_KEYS = ["name", "alias", "key", "origin", "url", "id", "description"];

export function rowTitle(item: unknown, fallback: string): string {
  if (typeof item === "string" && item) return item;
  if (item && typeof item === "object") {
    const o = item as Record<string, unknown>;
    for (const k of TITLE_KEYS) if (typeof o[k] === "string" && o[k]) return o[k] as string;
    for (const v of Object.values(o)) if (v && typeof v === "object" && !Array.isArray(v)) {
      const t = rowTitle(v, "");
      if (t) return t;
    }
  }
  return fallback;
}

export function ListWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const f = useForm();
  const errors = useProblems(path);
  const list = getAt(f.js, path);
  const items = Array.isArray(list) ? list : [];
  const item = desc.item!;
  const scalar = item.kind !== "object" && item.kind !== "secretRef" && item.kind !== "list" && item.kind !== "choice";
  const singular = item.title.replace(/s$/, "").toLowerCase();
  const heading = useId();
  const justAdded = useRef<number | null>(null);
  const rows = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const at = justAdded.current;
    if (at === null) return;
    justAdded.current = null;
    rows.current?.querySelector<HTMLElement>(`[data-row="${at}"] input, [data-row="${at}"] textarea`)?.focus();
  }, [items.length]);
  const atMax = desc.maxItems !== undefined && items.length >= desc.maxItems;
  return (
    <section className="field field--list" data-field={pathText(path)} aria-labelledby={heading}>
      <h3 id={heading} className="field__legend type-title-small">
        {desc.title} <span className="field__count-chip">{items.length}</span>
      </h3>
      <FieldMeta desc={desc} path={path} errors={errors} showErrors count={items.length} />
      <div ref={rows} className="rows">
        {items.length === 0 && <p className="rows__empty type-body-medium">No {desc.title.toLowerCase()} yet.</p>}
        {items.map((it, i) => {
          const p = [...path, i];
          const title = rowTitle(it, `${item.title} ${i + 1}`);
          return (
            <div key={i} className="row" data-row={i} role="group" aria-label={`${desc.title} ${i + 1}, ${title}`}>
              <div className="row__head">
                {!scalar && <span className="row__title type-title-small">{title}</span>}
                {scalar && <div className="row__field"><ItemScalar desc={item} path={p} label={`${singular} ${i + 1}`} /></div>}
                {!f.readOnly && (
                  <div className="row__actions">
                    <IconButton icon="expand_less" label={`Move ${singular} ${i + 1} up`} disabled={i === 0} onClick={() => f.ops.move(p, -1)} />
                    <IconButton icon="expand_more" label={`Move ${singular} ${i + 1} down`} disabled={i === items.length - 1} onClick={() => f.ops.move(p, 1)} />
                    <IconButton icon="delete" label={`Remove ${singular} ${i + 1}`} onClick={() => f.ops.remove(p)} />
                  </div>
                )}
              </div>
              {!scalar && <FieldView desc={{ ...item, title: "", help: undefined, more: undefined }} path={p} bare />}
            </div>
          );
        })}
      </div>
      {!f.readOnly && (
        <Button
          variant="tonal"
          icon="add"
          disabled={atMax}
          onClick={() => {
            f.ops.append(path, emptyValue(item));
            justAdded.current = items.length;
          }}
        >
          Add {singular}
        </Button>
      )}
    </section>
  );
}

function ItemScalar({ desc, path, label }: { desc: FieldDesc; path: Path; label: string }) {
  const f = useForm();
  const errors = useProblems(path);
  const v = getAt(f.js, path);
  if (desc.kind === "number") return <NumberWidget desc={{ ...desc, title: label }} path={path} />;
  if (desc.kind === "enum") return <EnumWidget desc={{ ...desc, title: label }} path={path} />;
  if (desc.kind === "ref") return <RefWidget desc={{ ...desc, title: label }} path={path} />;
  return (
    <TextField
      label={label}
      value={asText(v)}
      disabled={f.readOnly}
      autoCapitalize="off"
      autoCorrect="off"
      spellCheck={false}
      error={errors[0]}
      onChange={(e) => f.ops.set(path, e.target.value, keyOf(path))}
    />
  );
}

export function MapWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const f = useForm();
  const errors = useProblems(path);
  const map = getAt(f.js, path);
  const entries = map && typeof map === "object" && !Array.isArray(map) ? Object.entries(map as Record<string, unknown>) : [];
  const heading = useId();
  const valueDesc = desc.item!;
  return (
    <section className="field field--list" data-field={pathText(path)} aria-labelledby={heading}>
      <h3 id={heading} className="field__legend type-title-small">
        {desc.title} <span className="field__count-chip">{entries.length}</span>
      </h3>
      <FieldMeta desc={desc} path={path} errors={errors} showErrors />
      <div className="rows">
        {entries.length === 0 && <p className="rows__empty type-body-medium">No entries yet.</p>}
        {entries.map(([k, v]) => (
          <div key={k} className="row row--map" role="group" aria-label={`Entry ${k}`}>
            <KeyField key={k} name={k} disabled={f.readOnly} onCommit={(n) => n && n !== k && !(n in (map as object)) && f.ops.rename([...path, k], n)} />
            <TextField
              label={`Value of ${k}`}
              value={asText(v)}
              disabled={f.readOnly}
              autoCapitalize="off"
              autoCorrect="off"
              spellCheck={false}
              onChange={(e) => f.ops.set([...path, k], valueDesc.type === "integer" ? Number(e.target.value) : e.target.value, keyOf([...path, k]))}
            />
            {!f.readOnly && <IconButton icon="delete" label={`Remove entry ${k}`} onClick={() => f.ops.remove([...path, k])} />}
          </div>
        ))}
      </div>
      {!f.readOnly && (
        <Button
          variant="tonal"
          icon="add"
          onClick={() => {
            let n = 1;
            const existing = new Set(entries.map(([k]) => k));
            while (existing.has(`key${n}`)) n++;
            f.ops.set([...path, `key${n}`], "");
          }}
        >
          Add entry
        </Button>
      )}
    </section>
  );
}

/** A key is renamed when the field is left or Enter is pressed, so half-typed names never collide. */
function KeyField({ name, disabled, onCommit }: { name: string; disabled: boolean; onCommit: (n: string) => void }) {
  const [draft, setDraft] = useState(name);
  return (
    <TextField
      label={`Name of ${name}`}
      value={draft}
      disabled={disabled}
      autoCapitalize="off"
      autoCorrect="off"
      spellCheck={false}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={() => onCommit(draft.trim())}
      onKeyDown={(e) => {
        if (e.key === "Enter") onCommit(draft.trim());
      }}
    />
  );
}

/** A small YAML block in place for what the form does not build widgets for. */
export function YamlBlockWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const f = useForm();
  const value = getAt(f.js, path);
  const canonical = value === undefined ? "" : stringify(value, { lineWidth: 0 }).replace(/\n$/, "");
  const [draft, setDraft] = useState(canonical);
  const [error, setError] = useState<string | undefined>();
  const editing = useRef(false);
  useEffect(() => {
    if (!editing.current) setDraft(canonical);
  }, [canonical]);
  const errors = useProblems(path);
  const [editingEmpty, setEditingEmpty] = useState(false);
  if (canonical === "{}" && !editingEmpty && !error) {
    return (
      <Frame desc={desc} path={path}>
        <div className="field__value">
          <span className="type-body-medium">{desc.title}: on, no options</span>
          {!f.readOnly && (
            <Button variant="text" size="small" onClick={() => setEditingEmpty(true)}>
              Edit as YAML
            </Button>
          )}
        </div>
      </Frame>
    );
  }
  return (
    <Frame desc={desc} path={path}>
      <TextArea
        label={`${desc.title} as YAML`}
        value={draft}
        rows={Math.min(12, Math.max(3, draft.split("\n").length + 1))}
        disabled={f.readOnly}
        className="field__yaml"
        error={error ?? errors[0]}
        helper="Written back when you leave the field."
        spellCheck={false}
        autoCapitalize="off"
        onFocus={() => (editing.current = true)}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          editing.current = false;
          if (draft.trim() === canonical.trim()) return setError(undefined);
          if (draft.trim() === "") {
            setError(undefined);
            return f.ops.remove(path);
          }
          setError(f.ops.setYaml(path, draft));
        }}
      />
    </Frame>
  );
}

export function ChoiceWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const f = useForm();
  const value = getAt(f.js, path);
  const choices = desc.choices ?? [];
  const index = value === undefined ? -1 : choices.findIndex((c) => matchesBranch(c.schema, value));
  const active = index >= 0 ? choices[index] : undefined;
  return (
    <fieldset className="field field--group" data-field={pathText(path)}>
      <legend className="field__legend type-title-small">{desc.title}</legend>
      <ButtonGroup label={`${desc.title}: kind`} variant="connected" size="small">
        {choices.map((c, i) => (
          <Button key={c.label} variant={i === index ? "filled" : "outlined"} toggle selected={i === index} disabled={f.readOnly} aria-current={i === index ? "true" : undefined} onClick={() => i !== index && f.ops.set(path, emptyValue(c.field))}>
            {c.label}
          </Button>
        ))}
      </ButtonGroup>
      <FieldMeta desc={desc} path={path} />
      {active ? <FieldView desc={{ ...active.field, title: "", help: undefined, more: undefined }} path={path} bare /> : value !== undefined ? <YamlBlockWidget desc={{ ...desc, kind: "yaml" }} path={path} /> : null}
    </fieldset>
  );
}
