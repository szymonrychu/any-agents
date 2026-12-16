import { renderHook, act } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { useReviewPrefs } from "./prefs";

describe("useReviewPrefs", () => {
  beforeEach(() => localStorage.clear());

  it("starts with wrapping on and keeps a change", () => {
    const first = renderHook(() => useReviewPrefs());
    expect(first.result.current[0]).toEqual({ wrap: true, mode: "unified", whitespace: false });
    act(() => first.result.current[1]({ wrap: false, mode: "split", whitespace: true }));
    const second = renderHook(() => useReviewPrefs());
    expect(second.result.current[0]).toEqual({ wrap: false, mode: "split", whitespace: true });
  });

  it("ignores unreadable storage", () => {
    localStorage.setItem("review.prefs", "{nope");
    expect(renderHook(() => useReviewPrefs()).result.current[0].wrap).toBe(true);
  });
});
