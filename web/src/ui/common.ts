import { useEffect, useRef } from "react";
import type { ComponentType, CSSProperties, ReactNode, Ref, RefObject } from "react";

/** Elements returned through `ref`. They are custom elements or native ones; both have focus(). */
export type ElementRef<T extends HTMLElement = HTMLElement> = Ref<T>;

/** Props every wrapper passes to its element. */
export interface CommonProps {
  id?: string;
  className?: string;
  /** Custom properties only, for example "--m3e-icon-size". Everything else belongs in a stylesheet. */
  style?: CSSProperties;
  slot?: string;
  "aria-label"?: string;
  "aria-labelledby"?: string;
  "aria-describedby"?: string;
  "aria-controls"?: string;
  "aria-expanded"?: boolean;
  "aria-current"?: "page" | "true" | boolean;
  "aria-keyshortcuts"?: string;
  "data-testid"?: string;
}

/** Handlers of the Material elements receive the native DOM event, not a React synthetic one. */
export type ClickHandler = (event: MouseEvent) => void;

/**
 * The Material wrappers are typed by lit's property lists, which reject React's synthetic events and our
 * element refs. Our own props are the typed surface; the element is addressed loosely behind them.
 */
export type LooseElement = ComponentType<Record<string, unknown> & { children?: ReactNode }>;
export const loose = (component: unknown): LooseElement => component as LooseElement;

/**
 * m3e link elements (href) navigate inside an async click handler that runs before any bubbling listener, so
 * a handler that must cancel navigation (single-page routing) has to run in the capture phase.
 * Returns a ref for the element. The handler runs for plain left clicks only; modifier clicks keep native behaviour.
 */
export function useCaptureClick(handler: ClickHandler | undefined, enabled: boolean): RefObject<HTMLElement | null> {
  const ref = useRef<HTMLElement>(null);
  const latest = useRef(handler);
  useEffect(() => {
    latest.current = handler;
  });
  useEffect(() => {
    const el = ref.current;
    if (!el || !enabled) return;
    const on = (e: MouseEvent) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
      latest.current?.(e);
    };
    el.addEventListener("click", on, { capture: true });
    return () => el.removeEventListener("click", on, { capture: true });
  }, [enabled]);
  return ref;
}
