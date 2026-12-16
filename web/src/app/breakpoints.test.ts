import { describe, expect, it } from "vitest";
import { atLeast, breakpointFor } from "./breakpoints";

describe("breakpoints", () => {
  it("follows the Material window classes", () => {
    expect(breakpointFor(320)).toBe("compact");
    expect(breakpointFor(599)).toBe("compact");
    expect(breakpointFor(600)).toBe("medium");
    expect(breakpointFor(839)).toBe("medium");
    expect(breakpointFor(840)).toBe("expanded");
    expect(breakpointFor(1199)).toBe("expanded");
    expect(breakpointFor(1200)).toBe("large");
    expect(breakpointFor(1599)).toBe("large");
    expect(breakpointFor(1600)).toBe("xlarge");
  });

  it("compares classes", () => {
    expect(atLeast("large", "expanded")).toBe(true);
    expect(atLeast("medium", "expanded")).toBe(false);
    expect(atLeast("expanded", "expanded")).toBe(true);
  });
});
