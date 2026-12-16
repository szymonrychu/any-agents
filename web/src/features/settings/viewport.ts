import { useEffect, useState } from "react";
import type { RefObject } from "react";

/** Height of the on-screen keyboard, from the visual viewport. Zero where there is none. */
export function useKeyboardInset(): number {
  const [inset, setInset] = useState(0);
  useEffect(() => {
    const vv = window.visualViewport;
    if (!vv) return;
    const update = () => setInset(Math.max(0, Math.round(window.innerHeight - vv.height - vv.offsetTop)));
    update();
    vv.addEventListener("resize", update);
    vv.addEventListener("scroll", update);
    return () => {
      vv.removeEventListener("resize", update);
      vv.removeEventListener("scroll", update);
    };
  }, []);
  return inset;
}

/** Keeps the focused field above the keyboard: when a field gets focus, scroll it to the middle once the keyboard is up. */
export function useKeepFocusVisible(root: RefObject<HTMLElement | null>): void {
  useEffect(() => {
    const el = root.current;
    if (!el) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const onFocus = (e: FocusEvent) => {
      const t = e.target;
      if (!(t instanceof HTMLElement) || !t.matches("input, textarea, [contenteditable='true'], .cm-content")) return;
      clearTimeout(timer);
      timer = setTimeout(() => t.scrollIntoView({ block: "center", behavior: "auto" }), 300);
    };
    el.addEventListener("focusin", onFocus);
    return () => {
      el.removeEventListener("focusin", onFocus);
      clearTimeout(timer);
    };
  }, [root]);
}
