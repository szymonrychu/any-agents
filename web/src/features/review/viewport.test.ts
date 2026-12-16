import { describe, expect, it } from "vitest";
import { keyboardInset } from "./viewport";

describe("keyboardInset", () => {
  it("is the height the keyboard covers", () => {
    expect(keyboardInset(844, { height: 508, offsetTop: 0 })).toBe(336);
  });
  it("is zero when the page was resized or there is no visual viewport", () => {
    expect(keyboardInset(500, { height: 500, offsetTop: 0 })).toBe(0);
    expect(keyboardInset(844, null)).toBe(0);
  });
  it("counts a scrolled visual viewport", () => {
    expect(keyboardInset(844, { height: 400, offsetTop: 44 })).toBe(400);
  });
});
