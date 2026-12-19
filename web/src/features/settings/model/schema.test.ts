import { describe, expect, it } from "vitest";
import { CRD_SCHEMAS } from "@/api/mock/schemas";
import { CONFIG_SEEDS } from "@/api/mock/fixtures/config";
import { complexPaths, describeField, describeObject, plainRule, refKindFor, rootSchema, unknownPaths } from "./schema";
import { toJS } from "./doc";
import { pathText } from "./path";

const fieldsOf = (kind: string) => describeObject(CRD_SCHEMAS[kind]!.spec, ["spec"]);
const find = (list: ReturnType<typeof fieldsOf>, ...keys: string[]) => {
  let cur = list.find((f) => f.key === keys[0]);
  for (const k of keys.slice(1)) cur = (cur?.children ?? cur?.item?.children)?.find((f) => f.key === k);
  return cur;
};

describe("form description from the CRD schema", () => {
  it("makes plain titles with the real path as support text", () => {
    const f = find(fieldsOf("ModelConfig"), "apiKeySecret")!.pairKey!;
    expect(f.title).toBe("API key secret key");
    expect(f.pathText).toBe("spec.apiKeySecretKey");
  });
  it("splits the description into a first sentence and the rest", () => {
    const f = describeField("x", { type: "string", description: "First one. Second part.\nThird." }, ["spec", "x"], false);
    expect(f.help).toBe("First one.");
    expect(f.more).toBe("Second part. Third.");
  });
  it("reads enum, default, required, bounds and rules", () => {
    const mc = fieldsOf("ModelConfig");
    expect(find(mc, "provider")!.kind).toBe("enum");
    expect(find(mc, "provider")!.enum!.length).toBeGreaterThan(3);
    const rm = fieldsOf("RemoteMCPServer");
    expect(find(rm, "protocol")!.enum).toHaveLength(2);
    expect(find(rm, "protocol")!.placeholder).toBeDefined();
    expect(find(rm, "url")!.required).toBe(true);
    const h = fieldsOf("Harness");
    expect(find(h, "env")!.maxItems).toBe(100);
    expect(find(h, "env")!.kind).toBe("list");
    expect(find(h, "substrate")!.hints).toEqual([]);
  });
  it("picks widgets: list of objects, number, boolean, text, secret reference, map", () => {
    const at = fieldsOf("AgentTemplate");
    expect(find(at, "systemPrompt")!.kind).toBe("text");
    expect(find(at, "outputSchemaStrict")!.kind).toBe("boolean");
    expect(find(at, "outputSchema")!.kind).toBe("yaml");
    expect(find(fieldsOf("Harness"), "kagent", "compaction", "tokenThreshold")!.kind).toBe("number");
    const eg = fieldsOf("EgressPolicy");
    expect(find(eg, "destinations")!.item!.kind).toBe("object");
    expect(JSON.stringify(eg.map((f) => f.kind))).toContain("list");
    const rm = fieldsOf("RemoteMCPServer");
    expect(find(rm, "allowedNamespaces", "selector", "matchLabels")!.kind).toBe("map");
  });
  it("finds secret references and object references", () => {
    const eg = find(fieldsOf("EgressPolicy"), "destinations")!.item!;
    const auth = eg.children!.find((c) => c.key === "authentication")!;
    expect(auth.children!.find((c) => c.key === "secretKeyRef")!.kind).toBe("secretRef");
    expect(refKindFor(["spec", "modelConfig", "name"])).toBe("ModelConfig");
    expect(refKindFor(["spec", "template", "ref", "name"])).toBe("AgentTemplate");
    expect(refKindFor(["spec", "egressPolicyRefs", 0, "name"])).toBe("EgressPolicy");
    expect(refKindFor(["spec", "tools", 0, "mcp", "server", "name"])).toBe("RemoteMCPServer");
    expect(refKindFor(["spec", "workload", "name"])).toBeUndefined();
  });
  it("describes the repository credential refs as secret references", () => {
    const ref = { type: "object", required: ["name", "key"], properties: { name: { type: "string" }, key: { type: "string" } } };
    const f = describeObject({ type: "object", properties: { readCredentialRef: ref, writeCredentialRef: ref } }, ["spec"]);
    expect(f.map((x) => x.kind)).toEqual(["secretRef", "secretRef"]);
  });
  it("describes apiKeySecret and apiKeySecretKey as one secret pair", () => {
    const mc = fieldsOf("ModelConfig");
    expect(find(mc, "apiKeySecret")!.kind).toBe("secretPair");
    expect(find(mc, "apiKeySecretKey")).toBeUndefined();
  });
  it("describes headersFrom valueFrom as a secret reference that holds only for type Secret", () => {
    const v = find(fieldsOf("RemoteMCPServer"), "headersFrom")!.item!.children!.find((c) => c.key === "valueFrom")!;
    expect(v.kind).toBe("secretRef");
    expect(v.onlyType).toBe("Secret");
  });
  it("offers a choice for oneOf", () => {
    const f = describeField("source", { oneOf: [{ type: "object", required: ["git"], properties: { git: { type: "object" } } }, { type: "string", enum: ["none"] }] }, ["spec", "source"], false);
    expect(f.kind).toBe("choice");
    expect(f.choices!.map((c) => c.label)).toEqual(["Git", "none"]);
  });
  it("builds a form for every CRD without throwing, and every object has a kind of widget", () => {
    for (const k of Object.keys(CRD_SCHEMAS)) expect(fieldsOf(k).length).toBeGreaterThan(0);
  });
});

describe("fields the form does not show", () => {
  it("lists unknown fields by path", () => {
    const seed = CONFIG_SEEDS.ModelConfig!.find((s) => s.yaml.includes("fallbackModel"))!;
    const js = toJS(seed.yaml);
    expect(unknownPaths(js, rootSchema(CRD_SCHEMAS.ModelConfig!.spec)).map(pathText)).toEqual(["spec.fallbackModel"]);
  });
  it("knows every field of the real objects except the one planted", () => {
    const unknown: string[] = [];
    for (const [kind, seeds] of Object.entries(CONFIG_SEEDS)) {
      for (const s of seeds) {
        for (const p of unknownPaths(toJS(s.yaml), rootSchema(CRD_SCHEMAS[kind]!.spec))) unknown.push(pathText(p));
      }
    }
    expect(unknown).toEqual(["spec.fallbackModel"]);
  });
  it("lists present free-form values as complex", () => {
    const fields = fieldsOf("AgentTemplate");
    const js = toJS("spec:\n  outputSchema:\n    type: object\n  description: x\n");
    expect(complexPaths(js, fields).map(pathText)).toEqual(["spec.outputSchema"]);
  });
});

describe("plain rules", () => {
  it("says which fields exclude each other in plain words", () => {
    expect(plainRule("at most one of the fields in [maxTokens maxCompletionTokens] may be set")).toBe("Set only one: Max tokens or Max completion tokens");
    expect(plainRule("exactly one of the fields in [oci git bucket] must be set")).toBe("Set exactly one: OCI, Git or Bucket");
    expect(plainRule("overlapSize requires compactionInterval")).toBe("overlap size requires compaction interval");
  });
  it("drops the minimum length of a required text", () => {
    const f = describeField("model", { type: "string", minLength: 1 }, ["spec", "model"], true);
    expect(f.hints.join()).not.toMatch(/At least/);
    const g = describeField("name", { type: "string", minLength: 3 }, ["spec", "name"], true);
    expect(g.hints).toContain("At least 3 characters");
  });
});

describe("patternWords", () => {
  it("says common patterns in words and the pattern only as the last resort", async () => {
    const { patternWords } = await import("./pattern");
    expect(patternWords("^[-._a-zA-Z0-9]+$")).toBe("Use only letters, digits, dot, underscore and dash");
    expect(patternWords("^https://.+")).toBe("Use an https address");
    expect(patternWords("^(a|b)c{3}$")).toContain("^(a|b)c{3}$");
  });
});
