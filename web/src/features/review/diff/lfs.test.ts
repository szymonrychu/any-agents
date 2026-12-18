import { describe, expect, it } from "vitest";
import { lfsHidesDiff, lfsWords, sizeWords } from "./lfs";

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

  it("have no diff in any case, also with no size at all", () => {
    expect(lfsHidesDiff({ oldSize: 12 * MB, newSize: null })).toBe(true);
    expect(lfsHidesDiff({ oldSize: null, newSize: null })).toBe(true);
    expect(lfsHidesDiff(null)).toBe(false);
  });

  it("round up to the next unit instead of reading 1000 KB", () => {
    expect(sizeWords(999_600)).toBe("1 MB");
    expect(sizeWords(999_400)).toBe("999 KB");
    expect(sizeWords(999_950_000)).toBe("1 GB");
    expect(sizeWords(999)).toBe("999 bytes");
  });
});
