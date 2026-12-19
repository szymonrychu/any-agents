import { useState } from "react";
import { skillEntry, useSkillCategories, useSkills } from "@/api";
import type { SkillEntry, SkillSummary } from "@/api";
import { Button, Select } from "@/ui";
import type { Path } from "../model/path";
import type { FieldDesc } from "../model/schema";
import { getAt, useForm } from "./context";
import { ListWidget } from "./fields";

const NATIVE = "written in any-skills, cannot be mounted";

const same = (a: unknown, b: SkillEntry): boolean => {
  const e = a as Partial<SkillEntry> | null;
  return e?.name === b.name && e.source?.git?.url === b.source.git.url && e.source.git.commit === b.source.git.commit && e.source.path === b.source.path;
};

export function SkillsWidget({ desc, path }: { desc: FieldDesc; path: Path }) {
  const f = useForm();
  const skills = useSkills().data ?? [];
  const categories = useSkillCategories().data ?? [];
  const [category, setCategory] = useState("");
  const list = getAt(f.js, path);
  const items: unknown[] = Array.isArray(list) ? list : [];

  const add = (picked: SkillSummary[]) => {
    const seen = [...items];
    for (const s of picked) {
      const e = skillEntry(s);
      if (!e || seen.some((x) => same(x, e))) continue;
      seen.push(e);
      f.ops.append(path, e);
    }
  };

  return (
    <>
      <ListWidget desc={desc} path={path} />
      {!f.readOnly &&
        (skills.length === 0 ? (
          <p className="type-body-medium">The skills catalogue is empty. Import skills in the Skills space first.</p>
        ) : (
          <>
            <Select
              label="Add a skill"
              value=""
              options={skills.map((s) => ({ value: s.name, label: skillEntry(s) ? s.name : `${s.name} (${NATIVE})`, disabled: !skillEntry(s) }))}
              onChange={(name) => add(skills.filter((s) => s.name === name))}
            />
            <Select label="Category" value={category} options={categories.map((c) => ({ value: c.name, label: c.name }))} onChange={setCategory} />
            <Button variant="tonal" disabled={!category} onClick={() => add(skills.filter((s) => s.category === category))}>
              Add category
            </Button>
          </>
        ))}
    </>
  );
}
