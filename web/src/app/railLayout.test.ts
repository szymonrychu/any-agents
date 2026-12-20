import { describe, expect, it } from "vitest";
import { railLayout } from "./railLayout";
import type { LevelKind, LevelMode } from "./railLayout";
import type { Breakpoint } from "./breakpoints";

type Row = [LevelKind[], Breakpoint, boolean, LevelMode[], boolean, boolean];

const cases: Row[] = [
  [["lane"], "large", false, ["lane"], false, true],
  [["lane"], "large", true, ["lane"], true, true],
  [["lane"], "medium", false, ["lane"], false, true],
  [["lane"], "compact", true, ["lane"], false, false],
  [["lane", "lane"], "large", false, ["hidden", "lane"], false, true],
  [["lane", "lane"], "xlarge", true, ["lane", "lane"], true, true],
  [["lane", "lane"], "compact", false, ["hidden", "lane"], false, false],
  [["lane", "lane", "detail"], "large", false, ["hidden", "lane", "detail"], false, false],
  [["lane", "lane", "detail"], "large", true, ["lane", "lane", "detail"], true, false],
  [["lane", "lane", "detail"], "medium", false, ["hidden", "lane", "detail"], false, false],
  [["lane", "lane", "detail"], "compact", true, ["hidden", "hidden", "detail"], false, false],
];

describe("railLayout", () => {
  it.each(cases)("%j at %s, expanded %s", (kinds, bp, expanded, modes, mainRail, placeholder) => {
    expect(railLayout(kinds, bp, expanded)).toEqual({ modes, mainRail, placeholder });
  });
});
