import { beforeEach, describe, expect, it } from "vitest";
import { RAIL_KEY, getRailMode, nextRailMode, parseRailMode, resetRailModeCache, setRailMode } from "./navPrefs";

describe("rail mode", () => {
  beforeEach(() => {
    localStorage.clear();
    resetRailModeCache();
  });

  it("defaults to expanded and ignores junk", () => {
    expect(parseRailMode(null)).toBe("expanded");
    expect(parseRailMode("sideways")).toBe("expanded");
    expect(getRailMode()).toBe("expanded");
  });

  it("cycles expanded, collapsed, hidden", () => {
    expect(nextRailMode("expanded")).toBe("collapsed");
    expect(nextRailMode("collapsed")).toBe("hidden");
    expect(nextRailMode("hidden")).toBe("expanded");
  });

  it("is stored per device", () => {
    setRailMode("hidden");
    expect(localStorage.getItem(RAIL_KEY)).toBe("hidden");
    resetRailModeCache();
    expect(getRailMode()).toBe("hidden");
  });
});
