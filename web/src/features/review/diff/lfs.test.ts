import { describe, expect, it } from "vitest";
import { lfsHidesDiff, lfsWords } from "./lfs";

const MB = 1_000_000;

describe("large files kept in LFS", () => {
  it("say what happened from the status and the sizes that are there", () => {
    expect(lfsWords("added", { oldSize: null, newSize: 12 * MB })).toBe("new, 12 MB");
    expect(lfsWords("deleted", { oldSize: 12 * MB, newSize: null })).toBe("deleted, was 12 MB");
    expect(lfsWords("modified", { oldSize: 10 * MB, newSize: 12 * MB })).toBe("12 MB, was 10 MB");
    expect(lfsWords("modified", { oldSize: null, newSize: 12 * MB })).toBe("moved into LFS, 12 MB");
    expect(lfsWords("modified", { oldSize: 12 * MB, newSize: null })).toBe("moved out of LFS, was 12 MB");
    expect(lfsWords("modified", { oldSize: null, newSize: null })).toBeNull();
    expect(lfsWords("modified", null)).toBeNull();
  });

  it("hide the diff, except when the file moved out of LFS", () => {
    expect(lfsHidesDiff("modified", { oldSize: 10 * MB, newSize: 12 * MB })).toBe(true);
    expect(lfsHidesDiff("deleted", { oldSize: 12 * MB, newSize: null })).toBe(true);
    expect(lfsHidesDiff("modified", { oldSize: 12 * MB, newSize: null })).toBe(false);
    expect(lfsHidesDiff("modified", { oldSize: null, newSize: null })).toBe(false);
  });
});
