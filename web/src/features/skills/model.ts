import type { RepoImportInput, RepoScan, RepoSkill } from "@/api";

export interface Pick {
  rename: string;
}

export type CategoryMode = { kind: "proposed" } | { kind: "plugin" } | { kind: "named"; name: string };

export interface ImportRow {
  skill: RepoSkill;
  selectable: boolean;
  reason: string;
  group: string;
  duplicateOf: string;
  label: string;
  nameless: boolean;
}

export interface ImportGroup {
  folder: string;
  rows: ImportRow[];
  selectable: number;
}

const REASONS: Partial<Record<RepoSkill["status"], string>> = {
  unchanged: "Already imported at this commit.",
  edited: "Edited here; importing replaces the edits with this commit.",
  taken: "The name belongs to another skill.",
  blocked: "It cannot be imported.",
};

export const STATUS_FILTERS = [
  { key: "new", label: "New" },
  { key: "updated", label: "Updated" },
  { key: "imported", label: "Imported" },
  { key: "taken", label: "Taken" },
  { key: "blocked", label: "Blocked" },
] as const;

export type StatusFilter = (typeof STATUS_FILTERS)[number]["key"];

const FILTER_OF: Record<RepoSkill["status"], StatusFilter> = {
  new: "new",
  update: "updated",
  edited: "updated",
  unchanged: "imported",
  taken: "taken",
  blocked: "blocked",
};

export const filterOf = (row: ImportRow): StatusFilter => FILTER_OF[row.skill.status];

export function pluginFolder(path: string): string {
  const nested = /^(.+)\/skills\/[^/]+$/.exec(path);
  if (nested) return nested[1]!;
  if (/^skills\/[^/]+$/.test(path)) return "";
  const at = path.lastIndexOf("/");
  return at < 0 ? "" : path.slice(0, at);
}

const slug = (folder: string) =>
  (folder.split("/").pop() ?? "").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");

const nameOf = (skill: RepoSkill, picks: ReadonlyMap<string, Pick>) => picks.get(skill.path)?.rename.trim() || skill.name;

export function importRows(scan: RepoScan, picks: ReadonlyMap<string, Pick> = new Map()): ImportRow[] {
  return scan.skills.map((skill) => {
    const selectable = skill.status === "new" || skill.status === "update" || skill.status === "edited" || skill.status === "taken";
    const reason = skill.status === "edited" ? REASONS.edited! : selectable && skill.status !== "taken" ? "" : skill.problems.join(" ") || REASONS[skill.status] || "";
    const other = picks.has(skill.path) ? scan.skills.find((o) => o.path !== skill.path && picks.has(o.path) && nameOf(o, picks) !== "" && nameOf(o, picks) === nameOf(skill, picks)) : undefined;
    return { skill, selectable, reason, group: pluginFolder(skill.path), duplicateOf: other?.path ?? "", label: skill.name || skill.path.split("/").pop()!, nameless: skill.name === "" };
  });
}

export function importGroups(rows: ImportRow[]): ImportGroup[] {
  const by = new Map<string, ImportRow[]>();
  rows.forEach((r) => by.set(r.group, [...(by.get(r.group) ?? []), r]));
  return [...by.keys()]
    .sort((a, b) => (a === "" ? -1 : b === "" ? 1 : a < b ? -1 : a > b ? 1 : 0))
    .map((folder) => ({ folder, rows: by.get(folder)!, selectable: by.get(folder)!.filter((r) => r.selectable).length }));
}

export function defaultCategoryMode(scan: RepoScan): CategoryMode {
  return new Set(scan.skills.map((s) => pluginFolder(s.path))).size >= 2 ? { kind: "plugin" } : { kind: "proposed" };
}

export function needsRename(rows: ImportRow[], picks: ReadonlyMap<string, Pick>): ImportRow[] {
  return rows.filter((r) => picks.has(r.skill.path) && (r.duplicateOf !== "" || (r.skill.status === "taken" && !picks.get(r.skill.path)!.rename.trim())));
}

export const renameCount = (rows: ImportRow[], picks: ReadonlyMap<string, Pick>): number => new Set(needsRename(rows, picks).map((r) => nameOf(r.skill, picks))).size;

export function importInput(scan: RepoScan, picks: ReadonlyMap<string, Pick>, mode: CategoryMode): RepoImportInput {
  return {
    repo: scan.repo,
    version: scan.version,
    sha: scan.sha,
    category: mode.kind === "named" ? mode.name : "",
    skills: scan.skills
      .filter((s) => picks.has(s.path))
      .map((s) => ({ path: s.path, name: nameOf(s, picks), category: mode.kind === "plugin" ? slug(pluginFolder(s.path)) : "" })),
  };
}
