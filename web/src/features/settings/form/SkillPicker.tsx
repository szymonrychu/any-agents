import { useMemo, useState } from "react";
import { useSkillsClosure, useSkillsGraph } from "@/api";
import type { SkillClosureEntry, SkillSummary } from "@/api";
import { Button, Checkbox, SearchField } from "@/ui";

export function SkillPicker({
  skills,
  attached,
  bound,
  onConfirm,
}: {
  skills: SkillSummary[];
  attached: string[];
  bound: (tool: string) => boolean;
  onConfirm: (entries: SkillClosureEntry[]) => void;
}) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const [chosen, setChosen] = useState<string[]>([]);
  const edges = useSkillsGraph(false).data?.edges ?? [];
  const closure = useSkillsClosure(chosen);
  const needs = (name: string) => edges.filter((e) => e.source === name).map((e) => e.target);

  const groups = useMemo(() => {
    const term = q.trim().toLowerCase();
    const by = new Map<string, SkillSummary[]>();
    for (const s of skills) {
      if (term && !`${s.name} ${s.description}`.toLowerCase().includes(term)) continue;
      by.set(s.category, [...(by.get(s.category) ?? []), s]);
    }
    return [...by.entries()].sort(([a], [b]) => (a < b ? -1 : 1));
  }, [skills, q]);

  const pickable = (s: SkillSummary) => !!s.artifact && !!s.artifactPath && !attached.includes(s.name);
  const toggle = (names: string[], on: boolean) => setChosen((c) => (on ? [...new Set([...c, ...names])] : c.filter((n) => !names.includes(n))));

  const members = closure.data ?? [];
  const added = members.filter((m) => !m.requested && !attached.includes(m.name));
  const fresh = members.filter((m) => !attached.includes(m.name));
  const unexported = fresh.filter((m) => !m.artifact || !m.artifactPath);
  const unbound = fresh.flatMap((m) => m.tools.filter((t) => !bound(t)).map((tool) => ({ skill: m.name, tool })));

  const close = () => {
    setOpen(false);
    setChosen([]);
    setQ("");
  };

  return (
    <div className="skill-picker">
      <div className="skill-picker__trigger">
        <Button variant="tonal" icon="add" aria-expanded={open} onClick={() => (open ? close() : setOpen(true))}>
          Add skills
        </Button>
      </div>
      {open && (
        <div className="skill-picker__panel" role="group" aria-label="Pick skills">
          <SearchField label="Search skills" value={q} onChange={setQ} />
          <div className="skill-picker__list">
            {groups.map(([category, list]) => {
              const free = list.filter(pickable).map((s) => s.name);
              const on = free.filter((n) => chosen.includes(n)).length;
              return (
                <div key={category} className="skill-picker__group" role="group" aria-label={category}>
                  <Checkbox label={category} checked={free.length > 0 && on === free.length} indeterminate={on > 0 && on < free.length} disabled={free.length === 0} onChange={(v) => toggle(free, v)} />
                  {list.map((s) => (
                    <div key={s.name} className="skill-picker__option" data-skill={s.name}>
                      <Checkbox label={s.name} checked={chosen.includes(s.name) || attached.includes(s.name)} disabled={!pickable(s)} onChange={(v) => toggle([s.name], v)} />
                      {!s.artifact && <span className="skill-picker__note type-body-small">not published yet</span>}
                      {needs(s.name).length > 0 && <span className="skill-picker__note type-body-small">needs {needs(s.name).join(", ")}</span>}
                    </div>
                  ))}
                </div>
              );
            })}
          </div>
          {chosen.length > 0 && (
            <div className="skill-picker__preview type-body-medium" aria-live="polite">
              {closure.error && <p className="field__error">{closure.error.message}</p>}
              {unexported.map((m) => (
                <p key={m.name} className="field__error">
                  {m.name}: bundle not exported yet, try again shortly
                </p>
              ))}
              {added.map((m) => (
                <p key={m.name}>
                  also adds {m.name} (needed by {m.requiredBy.join(", ")})
                </p>
              ))}
              {unbound.map((u) => (
                <p key={`${u.skill}/${u.tool}`} className="skill-picker__warn">
                  {u.skill}: {u.tool} is not bound by this template
                </p>
              ))}
            </div>
          )}
          <div className="skill-picker__actions">
            <Button
              variant="filled"
              disabled={fresh.length === 0 || unexported.length > 0}
              onClick={() => {
                onConfirm(fresh);
                close();
              }}
            >
              Add selected
            </Button>
            <Button variant="text" onClick={close}>
              Cancel
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
