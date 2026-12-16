import { useState } from "react";
import { Select, Switch, TextArea, TextField } from "@/ui";
import { getAt, useForm } from "../settings/form/context";
import { pathText } from "../settings/model/path";
import type { Path } from "../settings/model/path";

const key = (path: Path) => `f:${pathText(path)}`;

export function useFieldError(path: Path): string | undefined {
  return useForm().problems.get(pathText(path))?.[0];
}

/** A text value of the spec. Emptied, it leaves the spec, unless it is `required`. */
export function BoundText({ path, label, helper, required = false, placeholder }: { path: Path; label: string; helper?: string; required?: boolean; placeholder?: string }) {
  const f = useForm();
  const value = getAt(f.js, path);
  const text = typeof value === "string" ? value : value === undefined || value === null ? "" : String(value);
  return (
    <TextField
      label={label}
      value={text}
      helper={helper}
      placeholder={placeholder}
      disabled={f.readOnly}
      autoComplete="off"
      autoCapitalize="off"
      autoCorrect="off"
      spellCheck={false}
      error={useFieldError(path)}
      onChange={(e) => (e.target.value === "" && !required ? f.ops.remove(path) : f.ops.set(path, e.target.value, key(path)))}
    />
  );
}

export function BoundSelect({ path, label, options, helper, onPick }: { path: Path; label: string; options: { value: string; label: string }[]; helper?: string; onPick?: (v: string) => void }) {
  const f = useForm();
  const value = getAt(f.js, path);
  const current = typeof value === "string" ? value : "";
  const list = current && !options.some((o) => o.value === current) ? [{ value: current, label: current }, ...options] : options;
  return <Select label={label} value={current} options={list} helper={helper} disabled={f.readOnly} error={useFieldError(path)} onChange={(v) => (onPick ? onPick(v) : f.ops.set(path, v))} />;
}

export function BoundSwitch({ path, label, fallback }: { path: Path; label: string; fallback: boolean }) {
  const f = useForm();
  const value = getAt(f.js, path);
  return <Switch label={label} checked={typeof value === "boolean" ? value : fallback} disabled={f.readOnly} onChange={(on) => f.ops.set(path, on)} />;
}

/**
 * A list of short texts, one per line. While typing the field keeps its own text, so a new empty line stays;
 * the spec gets the lines that are not empty. Other fields of the same object are not touched.
 */
export function BoundLines<T>({
  path,
  label,
  helper,
  show,
  read,
  rows = 3,
}: {
  path: Path;
  label: string;
  helper?: string;
  show: (item: T) => string;
  read: (lines: string[]) => T[];
  rows?: number;
}) {
  const f = useForm();
  const value = getAt(f.js, path);
  const items = Array.isArray(value) ? (value as T[]) : [];
  const fromSpec = items.map(show).join("\n");
  const [typed, setTyped] = useState<{ text: string; spec: string } | null>(null);
  const text = typed && typed.spec === fromSpec ? typed.text : fromSpec;
  return (
    <TextArea
      label={label}
      helper={helper}
      rows={rows}
      value={text}
      disabled={f.readOnly}
      autoCapitalize="off"
      autoCorrect="off"
      spellCheck={false}
      error={useFieldError(path)}
      onChange={(e) => {
        const next = e.target.value;
        const list = read(next.split("\n").map((l) => l.trim()).filter(Boolean));
        const nextSpec = list.map(show).join("\n");
        setTyped({ text: next, spec: nextSpec });
        if (list.length === 0) f.ops.remove(path);
        else f.ops.set(path, list, key(path));
      }}
    />
  );
}
