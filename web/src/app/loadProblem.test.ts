import { describe, expect, it } from "vitest";
import { retryDelay } from "./LoadProblem";

describe("retryDelay", () => {
  it("doubles up to a minute and never goes under Retry-After", () => {
    expect([0, 1, 2, 3, 4, 8].map((n) => retryDelay(n))).toEqual([5, 10, 20, 40, 60, 60]);
    expect(retryDelay(0, 30_000)).toBe(30);
    expect(retryDelay(5, 90_000)).toBe(90);
  });
});
