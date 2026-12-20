import { useEffect, useRef } from "react";
import type { RefObject } from "react";

const MIN_TRAVEL = 64;
const NEVER_FROM = "m3e-tabs, pre, table";

export interface SwipeOptions {
  enabled: boolean;
  onPrev: () => void;
  onNext: () => void;
}

function startsInScroller(target: EventTarget | null, root: HTMLElement): boolean {
  for (let el = target instanceof Element ? target : null; el; el = el.parentElement) {
    if (el.matches(NEVER_FROM)) return true;
    const overflowX = getComputedStyle(el).overflowX;
    if ((overflowX === "auto" || overflowX === "scroll") && el.scrollWidth > el.clientWidth) return true;
    if (el === root) return false;
  }
  return false;
}

/** A horizontal swipe on `ref`: left calls onNext, right calls onPrev. The listeners are attached once and read the latest options. */
export function useSwipe(ref: RefObject<HTMLElement | null>, options: SwipeOptions): void {
  const latest = useRef(options);
  useEffect(() => {
    latest.current = options;
  });

  useEffect(() => {
    const root = ref.current;
    if (!root) return;
    let start: { x: number; y: number } | null = null;
    const onStart = (e: TouchEvent) => {
      const t = e.touches[0];
      start = e.touches.length === 1 && t && !startsInScroller(e.target, root) ? { x: t.clientX, y: t.clientY } : null;
    };
    const onEnd = (e: TouchEvent) => {
      const t = e.changedTouches[0];
      const from = start;
      start = null;
      if (!from || !t || !latest.current.enabled) return;
      const dx = t.clientX - from.x;
      const dy = t.clientY - from.y;
      if (Math.abs(dx) < MIN_TRAVEL || Math.abs(dx) < 2 * Math.abs(dy)) return;
      if (dx < 0) latest.current.onNext();
      else latest.current.onPrev();
    };
    root.addEventListener("touchstart", onStart, { passive: true });
    root.addEventListener("touchend", onEnd, { passive: true });
    return () => {
      root.removeEventListener("touchstart", onStart);
      root.removeEventListener("touchend", onEnd);
    };
  }, [ref]);
}
