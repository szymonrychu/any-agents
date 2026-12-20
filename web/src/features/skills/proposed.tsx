import { useSkillProposals, useSkillTools, useSkillsRoles } from "@/api";
import { Anchor } from "@/features/rag/Related";
import { Isolate } from "@/ui";
import "./skills.css";

export function Proposed() {
  const { write } = useSkillsRoles();
  const proposals = useSkillProposals(write).data ?? [];
  if (proposals.length === 0) return null;
  return (
    <section className="skl-latest" aria-labelledby="skl-proposed-title">
      <h2 id="skl-proposed-title" className="type-title-small">
        Proposed
      </h2>
      <ul className="skl-rows type-body-medium" aria-label="Proposed">
        {proposals.map((p) => (
          <li key={p.skill}>
            <Isolate>{p.skill}</Isolate> <span className="skl-muted">{`changed by ${p.by}, ${p.at}`}</span> <Anchor to={`/skills/${encodeURIComponent(p.skill)}/changes`}>Review changes</Anchor>
          </li>
        ))}
      </ul>
    </section>
  );
}

export function BrokenToolRefs() {
  const gone = (useSkillTools().data ?? []).filter((t) => t.gone && t.usedBy.length > 0);
  if (gone.length === 0) return null;
  return (
    <section className="skl-latest" aria-labelledby="skl-broken-title">
      <h2 id="skl-broken-title" className="type-title-small">
        Broken tool references
      </h2>
      <ul className="skl-rows type-body-medium" aria-label="Broken tool references">
        {gone.flatMap((t) =>
          t.usedBy.map((skill) => (
            <li key={`${t.id}/${skill}`}>
              <Isolate>{skill}</Isolate> <span className="skl-muted">references the gone tool</span> <Isolate>{`${t.server}/${t.name}`}</Isolate> <Anchor to={`/skills/${encodeURIComponent(skill)}/cards`}>Fix the references</Anchor>
            </li>
          )),
        )}
      </ul>
    </section>
  );
}
