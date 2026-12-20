import { useEffect, useRef, useState } from "react";
import type { RefObject } from "react";

const STEP = 0.1;

const dist = (t: TouchList) => Math.hypot(t[0]!.clientX - t[1]!.clientX, t[0]!.clientY - t[1]!.clientY);

export function useBoardZoom(scroller: RefObject<HTMLElement | null>, lanes: number) {
  const [zoom, setZoom] = useState(1);
  const [min, setMin] = useState(1);

  useEffect(() => {
    const el = scroller.current;
    if (!el || lanes === 0) return;
    const fit = () => {
      const style = getComputedStyle(el);
      const room = el.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
      const rem = parseFloat(getComputedStyle(document.documentElement).fontSize);
      const gap = parseFloat(getComputedStyle(el.firstElementChild ?? el).columnGap) || 0;
      const lane = parseFloat(style.getPropertyValue("--spc-lane")) * rem;
      const natural = lanes * lane + Math.max(0, lanes - 1) * gap;
      setMin(Math.min(1, Math.max(0.1, room / natural)));
    };
    fit();
    const observer = new ResizeObserver(fit);
    observer.observe(el);
    return () => observer.disconnect();
  }, [scroller, lanes]);

  const level = Math.min(1, Math.max(min, zoom));
  const live = useRef({ level, min });
  useEffect(() => {
    live.current = { level, min };
  });

  useEffect(() => {
    const el = scroller.current;
    if (!el) return;
    let from: { gap: number; level: number } | null = null;
    const onMove = (e: TouchEvent) => {
      if (e.touches.length !== 2) {
        from = null;
        return;
      }
      e.preventDefault();
      from ??= { gap: dist(e.touches), level: live.current.level };
      setZoom(Math.min(1, Math.max(live.current.min, (from.level * dist(e.touches)) / from.gap)));
    };
    const onEnd = () => (from = null);
    el.addEventListener("touchmove", onMove, { passive: false });
    el.addEventListener("touchend", onEnd);
    return () => {
      el.removeEventListener("touchmove", onMove);
      el.removeEventListener("touchend", onEnd);
    };
  }, [scroller]);

  const by = (d: number) => setZoom(Math.min(1, Math.max(min, level + d)));
  return { level, min, zoomIn: () => by(STEP), zoomOut: () => by(-STEP) };
}
