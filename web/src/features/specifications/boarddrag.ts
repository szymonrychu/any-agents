import { useEffect, useRef, useState } from "react";
import type { PointerEvent as ReactPointerEvent, RefObject } from "react";
import type { SpecStatus } from "@/api";

const HOLD_MS = 300;
const MOUSE_SLOP = 4;
const TOUCH_SLOP = 8;
const EDGE = 40;
const SCROLL_STEP = 6;

export interface Over {
  status: SpecStatus;
  before: string | null;
}

export interface Drag {
  name: string;
  x: number;
  y: number;
  dx: number;
  dy: number;
  w: number;
  over: Over | null;
}

function hit(x: number, y: number, name: string): Over | null {
  const lane = document.elementFromPoint(x, y)?.closest<HTMLElement>("[data-lane]");
  if (!lane) return null;
  const cards = [...lane.querySelectorAll<HTMLElement>("[data-spec]")].filter((c) => c.dataset.spec !== name);
  const next = cards.find((c) => {
    const r = c.getBoundingClientRect();
    return y < r.top + r.height / 2;
  });
  return { status: lane.dataset.lane as SpecStatus, before: next?.dataset.spec ?? null };
}

export function useCardDrag(scroller: RefObject<HTMLElement | null>, onDrop: (name: string, over: Over) => void) {
  const [drag, setDrag] = useState<Drag | null>(null);
  const drop = useRef(onDrop);
  useEffect(() => {
    drop.current = onDrop;
  });
  const stop = useRef<(() => void) | null>(null);
  const moved = useRef(false);
  useEffect(() => () => stop.current?.(), []);

  const press = (e: ReactPointerEvent<HTMLElement>, name: string) => {
    if (e.pointerType === "mouse" && e.button !== 0) return;
    stop.current?.();
    const touch = e.pointerType !== "mouse";
    const rect = e.currentTarget.getBoundingClientRect();
    const id = e.pointerId;
    const start = { x: e.clientX, y: e.clientY };
    const at = { ...start };
    let over: Over | null = null;
    let live = false;
    let timer: number | undefined;
    let scroll: number | undefined;
    let edge = 0;

    const update = () => {
      over = hit(at.x, at.y, name);
      setDrag({ name, x: at.x, y: at.y, dx: start.x - rect.left, dy: start.y - rect.top, w: rect.width, over });
    };
    const lift = () => {
      live = true;
      window.addEventListener("touchmove", block, { passive: false });
      update();
    };
    const block = (ev: TouchEvent) => ev.preventDefault();
    const end = () => {
      window.clearTimeout(timer);
      window.clearInterval(scroll);
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", cancel);
      window.removeEventListener("touchmove", block);
      stop.current = null;
      setDrag(null);
    };
    const move = (ev: PointerEvent) => {
      if (ev.pointerId !== id) return;
      at.x = ev.clientX;
      at.y = ev.clientY;
      if (!live) {
        const far = Math.hypot(at.x - start.x, at.y - start.y);
        if (touch && far > TOUCH_SLOP) end();
        else if (!touch && far > MOUSE_SLOP) lift();
        return;
      }
      const box = scroller.current?.getBoundingClientRect();
      edge = box ? (at.x < box.left + EDGE ? -1 : at.x > box.right - EDGE ? 1 : 0) : 0;
      if (edge && scroll === undefined) {
        scroll = window.setInterval(() => {
          scroller.current?.scrollBy({ left: edge * SCROLL_STEP });
          update();
        }, 16);
      } else if (!edge && scroll !== undefined) {
        window.clearInterval(scroll);
        scroll = undefined;
      }
      update();
    };
    const up = (ev: PointerEvent) => {
      if (ev.pointerId !== id) return;
      if (live) {
        moved.current = true;
        window.setTimeout(() => (moved.current = false), 0);
        if (over) drop.current(name, over);
      }
      end();
    };
    const cancel = (ev: PointerEvent) => {
      if (ev.pointerId === id) end();
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", cancel);
    if (touch) timer = window.setTimeout(lift, HOLD_MS);
    stop.current = end;
  };

  return { drag, press, wasDrag: () => moved.current };
}
