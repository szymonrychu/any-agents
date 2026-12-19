import { beforeEach, describe, expect, it } from "vitest";
import { RAIL_KEY, getRailMode, nextRailMode, parseRailMode, resetRailModeCache, setRailMode } from "./navPrefs";

describe("rail mode", () => {
  beforeEach(() => {
    localStorage.clear();
    resetRailModeCache();
  });

  it("defaults to collapsed and reads junk or a stored hidden as collapsed", () => {
    expect(parseRailMode(null)).toBe("collapsed");
    expect(parseRailMode("sideways")).toBe("collapsed");
    expect(parseRailMode("hidden")).toBe("collapsed");
    expect(getRailMode()).toBe("collapsed");
  });

  it("toggles collapsed and expanded", () => {
    expect(nextRailMode("collapsed")).toBe("expanded");
    expect(nextRailMode("expanded")).toBe("collapsed");
  });

  it("is stored per device", () => {
    setRailMode("expanded");
    expect(localStorage.getItem(RAIL_KEY)).toBe("expanded");
    resetRailModeCache();
    expect(getRailMode()).toBe("expanded");
  });
});
