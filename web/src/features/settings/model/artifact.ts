import type { Path } from "./path";

export interface ArtifactProblem {
  path: Path;
  message: string;
}

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);
const OCI = /^[^\s@]+@sha256:[0-9a-f]{64}$/;
const COMMIT = /^([0-9a-f]{40}|[0-9a-f]{64})$/i;

function sourceProblems(source: unknown, path: Path): ArtifactProblem[] {
  if (!isObj(source)) return [];
  const set = (["oci", "git", "bucket"] as const).filter((k) => source[k] !== undefined);
  if (set.length !== 1) return [{ path, message: "Set exactly one of oci, git or bucket" }];
  const out: ArtifactProblem[] = [];
  if (typeof source.oci === "string" && !OCI.test(source.oci)) out.push({ path: [...path, "oci"], message: "Pin the image to a digest: name@sha256 followed by 64 hex characters" });
  const git = source.git;
  if (isObj(git) && typeof git.commit === "string" && !COMMIT.test(git.commit)) out.push({ path: [...path, "git", "commit"], message: "Use the full commit id: 40 or 64 hex characters" });
  return out;
}

function listProblems(items: unknown, path: Path, plugin: boolean): ArtifactProblem[] {
  if (!Array.isArray(items)) return [];
  return items.flatMap((item, i) => {
    if (!isObj(item)) return [];
    const at = [...path, i];
    const out = sourceProblems(item.source, [...at, "source"]);
    if (plugin && !(Array.isArray(item.skills) && item.skills.length > 0)) out.push({ path: [...at, "skills"], message: "Select at least one skill, an empty selection enables nothing" });
    return out;
  });
}

/** Problems of the skills and plugins of an AgentTemplate, or of the inline template of an Agent. */
export function artifactProblems(js: unknown): ArtifactProblem[] {
  if (!isObj(js) || !isObj(js.spec)) return [];
  if (js.kind === "AgentTemplate") return [...listProblems(js.spec.skills, ["spec", "skills"], false), ...listProblems(js.spec.plugins, ["spec", "plugins"], true)];
  if (js.kind !== "Agent") return [];
  const template = js.spec.template;
  const inline = isObj(template) ? template.inline : undefined;
  if (!isObj(inline)) return [];
  const base = ["spec", "template", "inline"];
  return [...listProblems(inline.skills, [...base, "skills"], false), ...listProblems(inline.plugins, [...base, "plugins"], true)];
}
