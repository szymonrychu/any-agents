import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ago } from "@/features/agents/lib/format";
import { useNow } from "@/features/agents/lib/now";
import { resetPrefsCache, setPrefs } from "./prefs";
import { useEpaper } from "./useEpaper";

const NOW = Date.parse("2026-12-19T14:10:00Z");

describe("e-paper mode", () => {
  beforeEach(() => {
    localStorage.clear();
    resetPrefsCache();
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("follows the contrast preference", () => {
    const { result } = renderHook(() => useEpaper());
    expect(result.current).toBe(false);
    act(() => setPrefs({ contrast: "epaper" }));
    expect(result.current).toBe(true);
  });

  it("shows a relative time as an absolute one", () => {
    const iso = "2026-12-19T14:05:00Z";
    expect(ago(iso, NOW)).toBe("5 min ago");
    setPrefs({ contrast: "epaper" });
    expect(ago(iso, NOW)).toMatch(/^at \d{1,2} \w{3},? \d{2}:\d{2}$/);
  });

  it("starts no ticking clock", () => {
    const tick = vi.spyOn(globalThis, "setInterval");
    renderHook(() => useNow(1000));
    expect(tick).toHaveBeenCalledTimes(1);
    tick.mockClear();
    setPrefs({ contrast: "epaper" });
    renderHook(() => useNow(1000));
    expect(tick).not.toHaveBeenCalled();
  });
});
