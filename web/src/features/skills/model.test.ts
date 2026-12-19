import { describe, expect, it } from "vitest";
import type { RepoScan, RepoSkillStatus } from "@/api";
import { importRows, importedEntries, importInput } from "./model";

const SHA = "7d2e4f6a8b0c1d3e5f7a9b1c3d5e7f90a2b4c6d8";
const row = (name: string, status: RepoSkillStatus, problems: string[] = []) => ({ path: `skills/${name}`, name, description: "", category: "c", status, skill: "", problems });
const scan: RepoScan = {
  repo: "example-org/agent-skills",
  version: "main",
  sha: SHA,
  folder: "skills",
  problems: [],
  skills: [row("a", "new"), row("b", "update"), row("c", "blocked", ["No description."]), row("d", "taken", ["Name belongs to another skill."]), row("e", "unchanged")],
};

describe("import selection", () => {
  it("keeps new and update rows selectable and blocked and taken rows disabled with their reason", () => {
    const rows = importRows(scan);
    expect(rows.map((r) => r.selectable)).toEqual([true, true, false, false, false]);
    expect(rows[2]?.reason).toBe("No description.");
    expect(rows[3]?.reason).toBe("Name belongs to another skill.");
    expect(rows[0]?.reason).toBe("");
  });

  it("builds the import of the picked rows and the template entries of what was imported", () => {
    const input = importInput(scan, new Set(["skills/a", "skills/b"]), "ops");
    expect(input).toMatchObject({ repo: "example-org/agent-skills", version: "main", sha: SHA, category: "ops" });
    expect(input.skills.map((s) => s.path)).toEqual(["skills/a", "skills/b"]);
    const entries = importedEntries(scan, { sha: SHA, results: [{ path: "skills/a", skill: "a", result: "imported", reason: "" }, { path: "skills/b", skill: "", result: "refused", reason: "x" }] });
    expect(entries).toEqual([{ name: "a", source: { git: { url: "https://github.com/example-org/agent-skills", commit: SHA }, path: "skills/a" } }]);
  });
});
