import { useCallback, useState } from "react";

export interface ReviewPrefs {
  wrap: boolean;
  mode: "unified" | "split";
  whitespace: boolean;
}

const KEY = "review.prefs";
const DEFAULTS: ReviewPrefs = { wrap: true, mode: "unified", whitespace: false };

function read(): ReviewPrefs {
  try {
    const raw: unknown = JSON.parse(localStorage.getItem(KEY) ?? "null");
    if (raw && typeof raw === "object") {
      const o = raw as Partial<ReviewPrefs>;
      return { wrap: o.wrap ?? DEFAULTS.wrap, mode: o.mode === "split" ? "split" : "unified", whitespace: o.whitespace ?? DEFAULTS.whitespace };
    }
  } catch {
    /* unreadable: defaults */
  }
  return DEFAULTS;
}

/** Display choices, kept per device. */
export function useReviewPrefs(): [ReviewPrefs, (p: ReviewPrefs) => void] {
  const [prefs, set] = useState<ReviewPrefs>(read);
  const update = useCallback((p: ReviewPrefs) => {
    set(p);
    try {
      localStorage.setItem(KEY, JSON.stringify(p));
    } catch {
      /* storage full or blocked: the choice lasts until reload */
    }
  }, []);
  return [prefs, update];
}
