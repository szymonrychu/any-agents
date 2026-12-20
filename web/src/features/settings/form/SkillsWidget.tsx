import { useId } from "react";
import { useSkills, useSkillsGraph } from "@/api";
import { IconButton, Isolate } from "@/ui";
import { pathText } from "../model/path";
import type { Path } from "../model/path";
import type { FieldDesc } from "../model/schema";
import { getAt, useForm } from "./context";
import { SkillPicker } from "./SkillPicker";

const nameOf = (v: unknown): string => String((v as { name?: unknown } | null)?.name ?? "");

function boundTools(tools: unknown): Map<string, string[] | null> {
  const out = new Map<string, string[] | null>();
  for (const t of Array.isArray(tools) ? tools : []) {
    const mcp = (t as { mcp?: { server?: { name?: string }; tools?: string[] } } | null)?.mcp;
    const server = mcp?.server?.name;
    if (!server) continue;
    const listed = mcp.tools ?? [];
    if (listed.length === 0) out.set(server, null);
    else if (out.get(server) !== null) out.set(server, [...(out.get(server) ?? []), ...listed]);
  }
  return out;
}

export function SkillsWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const f = useForm();
  const skills = useSkills().data ?? [];
  const edges = useSkillsGraph(false).data?.edges ?? [];
  const heading = useId();
  const list = getAt(f.js, path);
  const items: unknown[] = Array.isArray(list) ? list : [];
  const attached = items.map(nameOf);
  const errors = f.problems.get(pathText(path)) ?? [];
  const bindings = boundTools(getAt(f.js, [...path.slice(0, -1), "tools"]));
  const bound = (tool: string) => {
    const [server = "", name = ""] = tool.split("/");
    const listed = bindings.get(server);
    return listed === null || (listed !== undefined && listed.includes(name));
  };
  const neededBy = (name: string) => edges.filter((e) => e.target === name && attached.includes(e.source)).map((e) => e.source);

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
        <p className="field__help">Skills this template mounts. A skill brings the skills it mentions.</p>
      </div>
      <div className="rows">
        {items.length === 0 && <p className="rows__empty type-body-medium">No skills yet.</p>}
        {items.map((it, i) => {
          const name = nameOf(it);
          const by = neededBy(name);
          const category = skills.find((s) => s.name === name)?.category;
          return (
            <div key={name || i} className="row" data-row={i} role="group" aria-label={`Skill ${i + 1}, ${name}`}>
              <div className="row__head">
                <span className="row__title type-title-small">
                  <Isolate>{name}</Isolate>
                  {category && <span className="skill-row__chip type-label-medium">{category}</span>}
                  {by.length > 0 && <span className="skill-row__chip type-label-medium">needed by {by.join(", ")}</span>}
                </span>
                {!f.readOnly && (
                  <div className="row__actions">
                    <IconButton icon="delete" label={`Remove skill ${name}`} disabled={by.length > 0} onClick={() => f.ops.remove([...path, i])} />
                  </div>
                )}
              </div>
            </div>
          );
        })}
      </div>
      {!f.readOnly &&
        (skills.length === 0 ? (
          <p className="type-body-medium">The skills catalogue is empty. Import skills in the Skills space first.</p>
        ) : (
          <SkillPicker
            skills={skills}
            attached={attached}
            bound={bound}
            onConfirm={(entries) => {
              for (const m of entries) f.ops.append(path, { name: m.name, source: { oci: m.artifact, path: m.artifactPath } });
            }}
          />
        ))}
    </section>
  );
}
