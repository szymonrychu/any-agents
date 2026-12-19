import { describe, expect, it } from "vitest";
import { railLayout } from "./railLayout";
import type { Breakpoint } from "./breakpoints";

const cases: [number, Breakpoint, string[], boolean][] = [
  [1, "large", ["full"], true],
  [1, "expanded", ["full"], true],
  [1, "compact", ["full"], false],
  [2, "large", ["full", "detail"], false],
  [2, "expanded", ["full", "detail"], false],
  [2, "medium", ["hidden", "detail"], false],
  [2, "compact", ["hidden", "detail"], false],
  [3, "xlarge", ["full", "thin", "detail"], false],
  [3, "large", ["full", "thin", "detail"], false],
  [3, "expanded", ["thin", "thin", "detail"], false],
  [3, "medium", ["hidden", "hidden", "detail"], false],
  [3, "compact", ["hidden", "hidden", "detail"], false],
  [4, "large", ["full", "thin", "thin", "detail"], false],
  [4, "expanded", ["thin", "thin", "thin", "detail"], false],
];

describe("railLayout", () => {
  it.each(cases)("%i levels at %s", (count, bp, modes, placeholder) => {
    expect(railLayout(count, bp)).toEqual({ modes, placeholder });
  });
});
