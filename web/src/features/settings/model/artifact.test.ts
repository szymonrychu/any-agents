import { describe, expect, it } from "vitest";
import { artifactProblems } from "./artifact";

const COMMIT = "a".repeat(40);
const DIGEST = `ghcr.io/x/skills@sha256:${"b".repeat(64)}`;
const template = (spec: unknown) => ({ kind: "AgentTemplate", spec });
const skill = (source: unknown) => template({ skills: [{ name: "s", source }] });
const messages = (js: unknown) => artifactProblems(js).map((p) => `${p.path.join(".")}: ${p.message}`);

describe("artifact sources", () => {
  it("accepts one pinned source", () => {
    expect(artifactProblems(skill({ oci: DIGEST }))).toEqual([]);
    expect(artifactProblems(skill({ git: { url: "https://github.com/a/b", commit: COMMIT } }))).toEqual([]);
    expect(artifactProblems(skill({ git: { url: "https://github.com/a/b", commit: "c".repeat(64) } }))).toEqual([]);
  });
  it("needs exactly one of oci, git and bucket", () => {
    expect(artifactProblems(skill({}))).toHaveLength(1);
    expect(artifactProblems(skill({ oci: DIGEST, git: { url: "https://x", commit: COMMIT } }))).toHaveLength(1);
  });
  it("pins oci to a sha256 digest and git to a full commit", () => {
    expect(messages(skill({ oci: "ghcr.io/x/skills:latest" }))).toEqual([expect.stringMatching(/^spec\.skills\.0\.source\.oci: .*sha256/)]);
    expect(messages(skill({ git: { url: "https://x", commit: "main" } }))).toEqual([expect.stringMatching(/^spec\.skills\.0\.source\.git\.commit: .*40 or 64/)]);
  });
  it("checks the inline template of an agent", () => {
    const agent = { kind: "Agent", spec: { template: { inline: { skills: [{ name: "s", source: { oci: "x" } }] } } } };
    expect(artifactProblems(agent)[0]!.path).toEqual(["spec", "template", "inline", "skills", 0, "source", "oci"]);
  });
});

describe("plugin bundles", () => {
  const plugin = (skills: unknown) => template({ plugins: [{ source: { oci: DIGEST }, skills }] });
  it("needs at least one selected skill", () => {
    expect(messages(plugin([]))).toEqual([expect.stringMatching(/^spec\.plugins\.0\.skills: /)]);
    expect(artifactProblems(plugin(undefined))).toHaveLength(1);
    expect(artifactProblems(plugin(["a"]))).toEqual([]);
  });
});
