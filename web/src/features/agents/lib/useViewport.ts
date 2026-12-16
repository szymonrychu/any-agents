import { useEffect, useState } from "react";
import type { RefObject } from "react";

/** How much of the bottom of the layout viewport the on-screen keyboard covers. */
export function keyboardInset(innerHeight: number, visualHeight: number, visualOffsetTop: number): number {
  return Math.max(0, Math.round(innerHeight - visualHeight - visualOffsetTop));
}

/**
 * Keeps the focused field above the on-screen keyboard: writes the covered height to --keyboard-inset on the
 * element, which pads its bottom so the field stays visible (visualViewport).
 */
export function useKeyboardInset(ref: RefObject<HTMLElement | null>): void {
  useEffect(() => {
    const vv = window.visualViewport;
    const el = ref.current;
    if (!vv || !el) return;
    const update = () => el.style.setProperty("--keyboard-inset", `${keyboardInset(window.innerHeight, vv.height, vv.offsetTop)}px`);
    update();
    vv.addEventListener("resize", update);
    vv.addEventListener("scroll", update);
    return () => {
      vv.removeEventListener("resize", update);
      vv.removeEventListener("scroll", update);
      el.style.removeProperty("--keyboard-inset");
    };
  }, [ref]);
}

/** Width of an element in CSS px, updated when it changes. */
export function useElementWidth(ref: RefObject<HTMLElement | null>): number {
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    let frame = 0;
    // The layout that follows a new width can resize this element again; reading it a frame later avoids a resize loop.
    const ro = new ResizeObserver((entries) => {
      const w = Math.round(entries[0]?.contentRect.width ?? 0);
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => setWidth(w));
    });
    ro.observe(el);
    return () => {
      cancelAnimationFrame(frame);
      ro.disconnect();
    };
  }, [ref]);
  return width;
}
