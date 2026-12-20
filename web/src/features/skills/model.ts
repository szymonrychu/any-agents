import type { RepoImportInput, RepoScan, RepoSkill } from "@/api";

export interface ImportRow {
  skill: RepoSkill;
  selectable: boolean;
  reason: string;
}

const REASONS: Partial<Record<RepoSkill["status"], string>> = {
  unchanged: "Already imported at this commit.",
  edited: "Edited here; importing replaces the edits with this commit.",
  taken: "The name belongs to another skill.",
  blocked: "It cannot be imported.",
};

export function importRows(scan: RepoScan): ImportRow[] {
  return scan.skills.map((skill) => {
    const selectable = skill.status === "new" || skill.status === "update" || skill.status === "edited";
    const reason = skill.status === "edited" ? REASONS.edited! : selectable ? "" : skill.problems.join(" ") || REASONS[skill.status] || "";
    return { skill, selectable, reason };
  });
}

export function importInput(scan: RepoScan, chosen: ReadonlySet<string>, category: string): RepoImportInput {
  return {
    repo: scan.repo,
    version: scan.version,
    sha: scan.sha,
    category,
    skills: scan.skills.filter((s) => chosen.has(s.path)).map((s) => ({ path: s.path, name: s.name, category: "" })),
  };
}
