import { useEffect, useRef, useState } from "react";
import type { RefObject } from "react";

const SCROLL_QUIET_MS = 1200;
const TOUCH_QUIET_MS = 1500;

/**
 * True while a person is using a list: the pointer is over it, a finger is on it, it is scrolling or scrolled
 * away from the top, or focus is inside. Events only; state changes happen in handlers.
 */
export function useInUse(ref: RefObject<HTMLElement | null>, scrollerRef: RefObject<HTMLElement | null>): boolean {
  const [hover, setHover] = useState(false);
  const [focus, setFocus] = useState(false);
  const [touch, setTouch] = useState(false);
  const [scrolling, setScrolling] = useState(false);
  const [away, setAway] = useState(false);
  const timers = useRef<{ scroll?: ReturnType<typeof setTimeout>; touch?: ReturnType<typeof setTimeout> }>({});

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const scroller = scrollerRef.current;
    const t = timers.current;
    const onEnter = (e: PointerEvent) => e.pointerType === "mouse" && setHover(true);
    const onLeave = () => setHover(false);
    const onIn = () => setFocus(true);
    const onOut = (e: FocusEvent) => setFocus(!!e.relatedTarget && el.contains(e.relatedTarget as Node));
    const onTouchStart = () => {
      clearTimeout(t.touch);
      setTouch(true);
    };
    const onTouchEnd = () => {
      clearTimeout(t.touch);
      t.touch = setTimeout(() => setTouch(false), TOUCH_QUIET_MS);
    };
    const onScroll = () => {
      setAway((scroller?.scrollTop ?? 0) > 8);
      setScrolling(true);
      clearTimeout(t.scroll);
      t.scroll = setTimeout(() => setScrolling(false), SCROLL_QUIET_MS);
    };
    el.addEventListener("pointerenter", onEnter);
    el.addEventListener("pointerleave", onLeave);
    el.addEventListener("focusin", onIn);
    el.addEventListener("focusout", onOut);
    el.addEventListener("touchstart", onTouchStart, { passive: true });
    el.addEventListener("touchend", onTouchEnd, { passive: true });
    el.addEventListener("touchcancel", onTouchEnd, { passive: true });
    scroller?.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      el.removeEventListener("pointerenter", onEnter);
      el.removeEventListener("pointerleave", onLeave);
      el.removeEventListener("focusin", onIn);
      el.removeEventListener("focusout", onOut);
      el.removeEventListener("touchstart", onTouchStart);
      el.removeEventListener("touchend", onTouchEnd);
      el.removeEventListener("touchcancel", onTouchEnd);
      scroller?.removeEventListener("scroll", onScroll);
      clearTimeout(t.scroll);
      clearTimeout(t.touch);
    };
  }, [ref, scrollerRef]);

  return hover || focus || touch || scrolling || away;
}
