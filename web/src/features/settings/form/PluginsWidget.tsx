import { useId } from "react";
import { usePlugins } from "@/api";
import type { Plugin } from "@/api";
import { Checkbox, IconButton, Isolate, Select } from "@/ui";
import { pathText } from "../model/path";
import type { Path } from "../model/path";
import type { FieldDesc } from "../model/schema";
import { getAt, useForm } from "./context";

export interface PluginBundle {
  source: { git: { url: string; commit: string }; path?: string };
  skills: string[];
}

export const bundleOf = (p: Plugin, skills: string[]): PluginBundle => ({
  source: { git: { url: p.repo, commit: p.commit }, ...(p.path ? { path: p.path } : {}) },
  skills,
});

const isBundle = (v: unknown): v is PluginBundle => typeof v === "object" && v !== null && typeof (v as PluginBundle).source === "object";

const sameSource = (b: PluginBundle, p: Plugin): boolean => b.source.git?.url === p.repo && b.source.git.commit === p.commit && (b.source.path ?? "") === p.path;

export function PluginsWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const f = useForm();
  const catalogue = usePlugins().data ?? [];
  const heading = useId();
  const list = getAt(f.js, path);
  const items = Array.isArray(list) ? list : [];
  const errors = f.problems.get(pathText(path)) ?? [];
  return (
    <section className="field field--list" data-field={pathText(path)} aria-labelledby={heading}>
      <h3 id={heading} className="field__legend type-title-small">
        {desc.title} <span className="field__count-chip">{items.length}</span>
      </h3>
      <div className="field__meta type-body-small">
        {errors.map((e) => (
          <p key={e} className="field__error">
            {e}
          </p>
        ))}
        <p className="field__help">Each entry pins one plugin at a commit and enables the skills you tick.</p>
      </div>
      <div className="rows">
        {items.length === 0 && <p className="rows__empty type-body-medium">No plugins yet.</p>}
        {items.map((it, i) => {
          if (!isBundle(it)) return null;
          const known = catalogue.find((p) => sameSource(it, p));
          const skills = Array.isArray(it.skills) ? it.skills : [];
          const at = [...path, i];
          const problems = f.problems.get(pathText([...at, "skills"])) ?? [];
          return (
            <div key={i} className="row" data-row={i} role="group" aria-label={`Plugin ${i + 1}, ${known?.name ?? it.source.git?.url ?? ""}`}>
              <div className="row__head">
                <span className="row__title type-title-small">
                  <Isolate>{known?.name ?? it.source.git?.url ?? `Plugin ${i + 1}`}</Isolate>
                </span>
                {!f.readOnly && (
                  <div className="row__actions">
                    <IconButton icon="delete" label={`Remove plugin ${i + 1}`} onClick={() => f.ops.remove(at)} />
                  </div>
                )}
              </div>
              {problems.map((e) => (
                <p key={e} className="field__error type-body-small">
                  {e}
                </p>
              ))}
              {known ? (
                known.skills.map((s) => (
                  <Checkbox
                    key={s}
                    label={s}
                    checked={skills.includes(s)}
                    disabled={f.readOnly}
                    onChange={(on) => f.ops.set([...at, "skills"], known.skills.filter((x) => (x === s ? on : skills.includes(x))))}
                  />
                ))
              ) : (
                <p className="type-body-medium">{skills.join(", ")}</p>
              )}
            </div>
          );
        })}
      </div>
      {!f.readOnly &&
        (catalogue.length === 0 ? (
          <p className="type-body-medium">The catalogue is empty. Add a plugin in the Plugins space first.</p>
        ) : (
          <Select
            label="Add a plugin"
            value=""
            options={catalogue.map((p) => ({ value: p.id, label: p.name }))}
            onChange={(id) => {
              const p = catalogue.find((x) => x.id === id);
              if (p) f.ops.append(path, bundleOf(p, []));
            }}
          />
        ))}
    </section>
  );
}
