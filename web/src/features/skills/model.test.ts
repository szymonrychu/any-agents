import { describe, expect, it } from "vitest";
import type { RepoScan, RepoSkillStatus } from "@/api";
import { defaultCategoryMode, needsRename, renameCount, importGroups, importInput, importRows, pluginFolder } from "./model";

const SHA = "7d2e4f6a8b0c1d3e5f7a9b1c3d5e7f90a2b4c6d8";
const at = (path: string, status: RepoSkillStatus, problems: string[] = []) => ({ path, name: path.split("/").pop()!, description: "", category: "c", status, skill: "", manual_only: false, problems });
const row = (name: string, status: RepoSkillStatus, problems: string[] = []) => at(`skills/${name}`, status, problems);
const scanOf = (skills: RepoScan["skills"]): RepoScan => ({ repo: "example-org/agent-skills", version: "main", sha: SHA, folder: "", problems: [], skills });
const scan = scanOf([row("a", "new"), row("b", "update"), row("c", "blocked", ["No description."]), row("d", "taken", ["Name belongs to another skill."]), row("e", "unchanged"), row("f", "edited")]);
const picks = (...paths: string[]) => new Map(paths.map((p) => [p, { rename: "" }]));

const plugins = scanOf([
  at("tools/lint", "new"),
  at("pstack/skills/review", "new"),
  at("harness/pstack/claude-code/skills/review", "new"),
  at("skills/root", "new"),
]);

describe("import selection", () => {
  it("keeps new, update, edited and taken rows selectable and blocked and unchanged rows disabled with their reason", () => {
    const rows = importRows(scan);
    expect(rows.map((r) => r.selectable)).toEqual([true, true, false, true, false, true]);
    expect(rows[2]?.reason).toBe("No description.");
    expect(rows[3]?.reason).toBe("Name belongs to another skill.");
    expect(rows[0]?.reason).toBe("");
  });

  it("builds the import of the picked rows", () => {
    const input = importInput(scan, picks("skills/a", "skills/b"), { kind: "named", name: "ops" });
    expect(input).toMatchObject({ repo: "example-org/agent-skills", version: "main", sha: SHA, category: "ops" });
    expect(input.skills).toEqual([
      { path: "skills/a", name: "a", category: "" },
      { path: "skills/b", name: "b", category: "" },
    ]);
  });

  it("lets an edited row be picked with a note that the edits are replaced", () => {
    const edited = importRows(scan)[5];
    expect(edited?.selectable).toBe(true);
    expect(edited?.reason).toBe("Edited here; importing replaces the edits with this commit.");
  });
});

describe("plugin folders", () => {
  it("names the folder of the four path shapes", () => {
    expect(pluginFolder("pstack/skills/a")).toBe("pstack");
    expect(pluginFolder("harness/pstack/claude-code/skills/a")).toBe("harness/pstack/claude-code");
    expect(pluginFolder("tools/a")).toBe("tools");
    expect(pluginFolder("skills/a")).toBe("");
    expect(pluginFolder("a")).toBe("");
  });

  it("orders groups with the root first and counts selectable rows", () => {
    const groups = importGroups(importRows(scanOf([...plugins.skills, at("tools/old", "unchanged")])));
    expect(groups.map((g) => g.folder)).toEqual(["", "harness/pstack/claude-code", "pstack", "tools"]);
    expect(groups.map((g) => g.selectable)).toEqual([1, 1, 1, 1]);
    expect(groups[3]?.rows).toHaveLength(2);
  });

  it("defaults the category mode to plugin folders only with two or more groups", () => {
    expect(defaultCategoryMode(plugins)).toEqual({ kind: "plugin" });
    expect(defaultCategoryMode(scan)).toEqual({ kind: "proposed" });
  });

  it("sends the plugin folder slug as the category of each pick and empty for the root group", () => {
    const input = importInput(plugins, picks("harness/pstack/claude-code/skills/review", "skills/root"), { kind: "plugin" });
    expect(input.category).toBe("");
    expect(input.skills.map((s) => s.category)).toEqual(["claude-code", ""]);
  });
});

describe("duplicates and renames", () => {
  const both = picks("pstack/skills/review", "harness/pstack/claude-code/skills/review");

  it("flags two picked rows of the same name and clears it on a rename that lands as the pick name", () => {
    const flagged = importRows(plugins, both);
    const dup = (path: string) => flagged.find((r) => r.skill.path === path)?.duplicateOf;
    expect(dup("pstack/skills/review")).toBe("harness/pstack/claude-code/skills/review");
    expect(dup("harness/pstack/claude-code/skills/review")).toBe("pstack/skills/review");
    expect(needsRename(flagged, both).length > 0).toBe(true);

    const renamed = new Map(both).set("pstack/skills/review", { rename: "review-pstack" });
    const rows = importRows(plugins, renamed);
    expect(rows.every((r) => !r.duplicateOf)).toBe(true);
    expect(needsRename(rows, renamed).length > 0).toBe(false);
    expect(importInput(plugins, renamed, { kind: "proposed" }).skills.map((s) => s.name)).toEqual(["review-pstack", "review"]);
  });

  it("counts one rename for a duplicate pair", () => {
    const both = picks("pstack/skills/review", "harness/pstack/claude-code/skills/review");
    expect(needsRename(importRows(plugins, both), both)).toHaveLength(2);
    expect(renameCount(importRows(plugins, both), both)).toBe(1);
  });

  it("does not flag a row that is not picked", () => {
    expect(importRows(plugins, picks("pstack/skills/review")).every((r) => !r.duplicateOf)).toBe(true);
  });

  it("blocks a picked taken row until it has a rename", () => {
    const p = picks("skills/d");
    expect(needsRename(importRows(scan, p), p).length > 0).toBe(true);
    const named = new Map([["skills/d", { rename: "d-local" }]]);
    expect(needsRename(importRows(scan, named), named).length > 0).toBe(false);
  });
});

describe("category modes", () => {
  it("sends a named category at the top level and leaves the picks empty", () => {
    const input = importInput(plugins, picks("tools/lint"), { kind: "named", name: "ops" });
    expect(input.category).toBe("ops");
    expect(input.skills[0]?.category).toBe("");
  });
});
