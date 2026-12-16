import { useEffect, useLayoutEffect, useState } from "react";
import type { RefObject } from "react";

/** How far the on-screen keyboard (or any browser bar) covers the bottom of the layout viewport. */
export function keyboardInset(innerHeight: number, vv: { height: number; offsetTop: number } | null): number {
  if (!vv) return 0;
  return Math.max(0, Math.round(innerHeight - vv.height - vv.offsetTop));
}

/**
 * While `active`, writes --review-kb (the covered height) and --review-vvh (the visible height) on the root element,
 * so a bottom sheet can sit above the keyboard. Does nothing without visualViewport.
 */
export function useKeyboardInset(active: boolean): void {
  useEffect(() => {
    const vv = window.visualViewport;
    if (!active || !vv) return;
    const root = document.documentElement;
    const update = () => {
      root.style.setProperty("--review-kb", `${keyboardInset(window.innerHeight, vv)}px`);
      root.style.setProperty("--review-vvh", `${Math.round(vv.height)}px`);
    };
    update();
    vv.addEventListener("resize", update);
    vv.addEventListener("scroll", update);
    return () => {
      vv.removeEventListener("resize", update);
      vv.removeEventListener("scroll", update);
      root.style.removeProperty("--review-kb");
      root.style.removeProperty("--review-vvh");
    };
  }, [active]);
}

/** Width of an element, kept current. Zero until measured. */
export function useWidth(ref: RefObject<HTMLElement | null>): number {
  const [w, setW] = useState(0);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    setW(el.clientWidth);
    // Applied a frame later: a width change can re-layout the observed element (split view), which would otherwise
    // raise "ResizeObserver loop completed with undelivered notifications".
    let frame = 0;
    const ro = new ResizeObserver(() => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => setW(el.clientWidth));
    });
    ro.observe(el);
    return () => {
      cancelAnimationFrame(frame);
      ro.disconnect();
    };
  }, [ref]);
  return w;
}

export function prefersReducedMotion(): boolean {
  return typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches === true;
}

/**
 * Scrolls a container to `top` with a lightly damped spring, so a file that is brought to the top settles instead
 * of stopping dead. Reduced motion jumps. A touch or wheel stops it. Resolves when it is at rest.
 */
export function springScrollTo(el: HTMLElement, where: number | (() => number)): Promise<void> {
  // A function is asked again on every frame, so layout that moves while it runs (a file folding) is followed.
  const aim = () => Math.max(0, Math.min(typeof where === "function" ? where() : where, el.scrollHeight - el.clientHeight));
  let target = aim();
  if (prefersReducedMotion() || Math.abs(target - el.scrollTop) < 2) {
    el.scrollTop = target;
    return Promise.resolve();
  }
  return new Promise((resolve) => {
    let x = el.scrollTop;
    let v = 0;
    let last = performance.now();
    let stopped = false;
    const stop = () => {
      stopped = true;
    };
    el.addEventListener("wheel", stop, { once: true, passive: true });
    el.addEventListener("touchstart", stop, { once: true, passive: true });
    const stiffness = 260;
    const damping = 2 * Math.sqrt(stiffness) * 0.85;
    const step = (now: number) => {
      if (stopped) return resolve();
      target = aim();
      const dt = Math.min(0.032, (now - last) / 1000);
      last = now;
      v += (-stiffness * (x - target) - damping * v) * dt;
      x += v * dt;
      el.scrollTop = x;
      if (Math.abs(v) < 4 && Math.abs(x - target) < 0.75) {
        el.scrollTop = target;
        el.removeEventListener("wheel", stop);
        el.removeEventListener("touchstart", stop);
        return resolve();
      }
      requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
  });
}
