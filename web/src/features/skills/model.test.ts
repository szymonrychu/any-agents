import { describe, expect, it } from "vitest";
import type { RepoScan, RepoSkillStatus } from "@/api";
import { importRows, importInput } from "./model";

const SHA = "7d2e4f6a8b0c1d3e5f7a9b1c3d5e7f90a2b4c6d8";
const row = (name: string, status: RepoSkillStatus, problems: string[] = []) => ({ path: `skills/${name}`, name, description: "", category: "c", status, skill: "", problems });
const scan: RepoScan = {
  repo: "example-org/agent-skills",
  version: "main",
  sha: SHA,
  folder: "skills",
  problems: [],
  skills: [row("a", "new"), row("b", "update"), row("c", "blocked", ["No description."]), row("d", "taken", ["Name belongs to another skill."]), row("e", "unchanged"), row("f", "edited")],
};

describe("import selection", () => {
  it("keeps new and update rows selectable and blocked and taken rows disabled with their reason", () => {
    const rows = importRows(scan);
    expect(rows.map((r) => r.selectable)).toEqual([true, true, false, false, false, true]);
    expect(rows[2]?.reason).toBe("No description.");
    expect(rows[3]?.reason).toBe("Name belongs to another skill.");
    expect(rows[0]?.reason).toBe("");
  });

  it("builds the import of the picked rows", () => {
    const input = importInput(scan, new Set(["skills/a", "skills/b"]), "ops");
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
