import { describe, expect, it } from "vitest";
import { isBelow } from "./useChildSelected";

describe("isBelow", () => {
  it("is false on the base and true below it", () => {
    expect(isBelow("/agents", "/agents")).toBe(false);
    expect(isBelow("/agents/", "/agents")).toBe(false);
    expect(isBelow("/agents/s1", "/agents")).toBe(true);
    expect(isBelow("/agentsx", "/agents")).toBe(false);
  });
});
