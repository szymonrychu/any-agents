import type { RepoImport, RepoImportInput, RepoScan, RepoSkill, SkillEntry } from "@/api";

export interface ImportRow {
  skill: RepoSkill;
  selectable: boolean;
  reason: string;
}

const REASONS: Partial<Record<RepoSkill["status"], string>> = {
  unchanged: "Already imported at this commit.",
  edited: "Edited in any-skills; importing would overwrite the edits.",
  taken: "The name belongs to another skill.",
  blocked: "It cannot be imported.",
};

export function importRows(scan: RepoScan): ImportRow[] {
  return scan.skills.map((skill) => {
    const selectable = skill.status === "new" || skill.status === "update";
    return { skill, selectable, reason: selectable ? "" : skill.problems.join(" ") || REASONS[skill.status] || "" };
  });
}

export function importInput(scan: RepoScan, chosen: ReadonlySet<string>, category: string): RepoImportInput {
  return {
    repo: scan.repo,
    version: scan.version,
    sha: scan.sha,
    category,
    skills: scan.skills.filter((s) => chosen.has(s.path)).map((s) => ({ path: s.path, name: s.name, category: "", overwrite: s.status === "update" })),
  };
}

export function importedEntries(scan: RepoScan, done: RepoImport): SkillEntry[] {
  return done.results
    .filter((r) => r.skill && (r.result === "imported" || r.result === "updated" || r.result === "unchanged"))
    .map((r) => ({ name: r.skill, source: { git: { url: `https://github.com/${scan.repo}`, commit: scan.sha }, path: r.path } }));
}
