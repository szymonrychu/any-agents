import { describe, expect, it } from "vitest";
import { placeOf } from "./placement";

describe("field placement", () => {
  it("puts skills and plugins of a template in the main section and its annotations behind more", () => {
    expect(placeOf("AgentTemplate", ["spec", "skills"])).toBe("main");
    expect(placeOf("AgentTemplate", ["spec", "plugins"])).toBe("main");
    expect(placeOf("AgentTemplate", ["metadata", "annotations"])).toBe("more");
  });
  it("does the same for the inline template of an agent", () => {
    expect(placeOf("Agent", ["spec", "template", "inline", "skills"])).toBe("main");
    expect(placeOf("Agent", ["spec", "template", "inline", "plugins"])).toBe("main");
  });
  it("leaves other fields and kinds alone", () => {
    expect(placeOf("AgentTemplate", ["spec", "tools"])).toBeUndefined();
    expect(placeOf("ModelConfig", ["spec", "skills"])).toBeUndefined();
  });
});
