import { describe, expect, it } from "vitest";
import { lastKey, parsePathText, pathText, plainTitle } from "./path";

describe("paths", () => {
  it("prints and parses", () => {
    const p = ["spec", "tools", 0, "mcp", "server"];
    expect(pathText(p)).toBe("spec.tools[0].mcp.server");
    expect(parsePathText("spec.tools[0].mcp.server")).toEqual(p);
    expect(parsePathText("spec.a[1][2]")).toEqual(["spec", "a", 1, 2]);
  });
  it("finds the last field name", () => {
    expect(lastKey(["spec", "tools", 3])).toBe("tools");
  });
  it("makes plain titles", () => {
    expect(plainTitle("apiKeySecretKey")).toBe("API key secret key");
    expect(plainTitle("openAI")).toBe("OpenAI");
    expect(plainTitle("maxTokens")).toBe("Max tokens");
    expect(plainTitle("terminateOnClose")).toBe("Terminate on close");
    expect(plainTitle("baseUrl")).toBe("Base URL");
  });
});
