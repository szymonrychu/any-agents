import { describe, expect, it } from "vitest";
import { CRD_SCHEMAS } from "@/api/mock/schemas";
import { CONFIG_SEEDS } from "@/api/mock/fixtures/config";
import { setAt } from "./doc";
import { rootSchema } from "./schema";
import { serverProblems, validateText } from "./validate";

const schemaOf = (k: string) => rootSchema(CRD_SCHEMAS[k]!.spec);
const LLAMA = CONFIG_SEEDS.ModelConfig!.find((s) => s.yaml.includes("llama-local"))!.yaml;

describe("validation", () => {
  it("accepts every real object", () => {
    for (const [kind, seeds] of Object.entries(CONFIG_SEEDS)) {
      for (const s of seeds) {
        const r = validateText(s.yaml, schemaOf(kind));
        expect(r.syntax).toEqual([]);
        expect(r.problems.map((p) => p.message)).toEqual([]);
      }
    }
  });
  it("turns an error path into a text range on that line", () => {
    const bad = setAt(setAt(LLAMA, ["spec", "openAI", "maxTokens"], -5), ["spec", "provider"], "Nonsense");
    const r = validateText(bad, schemaOf("ModelConfig"));
    const tokens = r.problems.find((p) => p.path.join(".") === "spec.openAI.maxTokens")!;
    expect(tokens.message).toMatch(/at least|whole/i);
    expect(bad.slice(tokens.from, tokens.to)).toBe("-5");
    expect(tokens.line).toBe(bad.slice(0, tokens.from).split("\n").length);
    const prov = r.problems.find((p) => p.path.join(".") === "spec.provider")!;
    expect(prov.message).toMatch(/^Must be one of/);
  });
  it("points a missing required field at its parent", () => {
    const r = validateText("apiVersion: a/v1\nkind: ModelConfig\nmetadata:\n  name: x\nspec:\n  provider: OpenAI\n", schemaOf("ModelConfig"));
    expect(r.problems.some((p) => p.path.join(".") === "spec.model" && p.message === "This is required")).toBe(true);
  });
  it("reports where broken yaml breaks", () => {
    const r = validateText("a: b\nc: [1, 2\nd: e\n", schemaOf("ModelConfig"));
    expect(r.syntax.length).toBeGreaterThan(0);
    expect(r.syntax[0]!.line).toBeGreaterThan(1);
    expect(r.problems).toEqual([]);
  });
  it("puts server errors at their fields", () => {
    const p = serverProblems(LLAMA, [{ path: "spec.openAI.maxTokens", message: "too big" }]);
    expect(LLAMA.slice(p[0]!.from, p[0]!.to)).toBe("2048");
  });
});
