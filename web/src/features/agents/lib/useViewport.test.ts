import { describe, expect, it } from "vitest";
import { keyboardInset } from "./useViewport";

describe("keyboardInset", () => {
  it("is the height the keyboard covers", () => {
    expect(keyboardInset(800, 500, 0)).toBe(300);
  });
  it("accounts for a scrolled visual viewport", () => {
    expect(keyboardInset(800, 500, 100)).toBe(200);
  });
  it("is never negative", () => {
    expect(keyboardInset(800, 800, 0)).toBe(0);
    expect(keyboardInset(800, 820, 0)).toBe(0);
  });
});
