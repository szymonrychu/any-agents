import { createContext, use, useCallback, useEffect, useLayoutEffect, useMemo, useReducer, useRef, useState } from "react";
import type { ReactNode } from "react";
import { IconButton } from "./Button";
import { Button } from "./Button";

export interface SnackbarMessage {
  message: string;
  /** Optional single action. The message stays readable in the live region either way. */
  action?: { label: string; onClick: () => void };
  /** Milliseconds, 4000 to 10000. Defaults to 6000. */
  duration?: number;
}

interface Api {
  show: (m: SnackbarMessage) => void;
  dismiss: () => void;
}

const Ctx = createContext<Api | null>(null);

export const SNACKBAR_DEFAULT_MS = 6000;

/**
 * A bar docked at the bottom of a screen (message field, decision bar, save bar) carries data-snackbar-dock.
 * The snackbar sits above the highest one that is on screen, so it never covers a field.
 */
function dockHeight(): number {
  let top = window.innerHeight;
  for (const el of document.querySelectorAll<HTMLElement>("[data-snackbar-dock]")) {
    const r = el.getBoundingClientRect();
    if (r.height > 0 && r.bottom > 0 && r.top < top) top = r.top;
  }
  return Math.max(0, window.innerHeight - top);
}

function useDockLift(active: boolean) {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!active || !el) return;
    const apply = () => el.style.setProperty("--app-snackbar-dock", `${dockHeight()}px`);
    apply();
    const ro = new ResizeObserver(apply);
    for (const d of document.querySelectorAll("[data-snackbar-dock]")) ro.observe(d);
    window.addEventListener("resize", apply);
    window.visualViewport?.addEventListener("resize", apply);
    return () => {
      ro.disconnect();
      window.removeEventListener("resize", apply);
      window.visualViewport?.removeEventListener("resize", apply);
    };
  }, [active]);
  return ref;
}

export function useSnackbar(): Api {
  const api = use(Ctx);
  if (!api) throw new Error("useSnackbar needs a SnackbarProvider");
  return api;
}

interface Item extends SnackbarMessage {
  key: number;
}

interface State {
  queue: Item[];
  counter: number;
  /** Text of the live region. Alternates an invisible suffix so a repeated message is announced again. */
  announce: string;
}

type Action = { type: "show"; message: SnackbarMessage } | { type: "dismiss" };

function announceText(message: string, n: number): string {
  return n % 2 ? `${message}\u00a0` : message;
}

function reducer(state: State, action: Action): State {
  if (action.type === "show") {
    const counter = state.counter + 1;
    const queue = [...state.queue, { ...action.message, key: counter }];
    return { queue, counter, announce: state.queue.length === 0 ? announceText(action.message.message, counter) : state.announce };
  }
  const queue = state.queue.slice(1);
  const next = queue[0];
  return { ...state, queue, announce: next ? announceText(next.message, next.key) : state.announce };
}

/**
 * Queue of snackbars, one visible at a time. Own component: m3e's static API shows a
 * 3 s message with no queue. The text is repeated in a polite live region that stays after the bar goes.
 */
export function SnackbarProvider({ children }: { children: ReactNode }) {
  const [{ queue, announce }, dispatch] = useReducer(reducer, { queue: [], counter: 0, announce: "" });
  const [paused, setPaused] = useState(false);
  const current = queue[0];
  const barRef = useDockLift(current !== undefined);

  const show = useCallback((message: SnackbarMessage) => dispatch({ type: "show", message }), []);
  const dismiss = useCallback(() => dispatch({ type: "dismiss" }), []);
  const api = useMemo(() => ({ show, dismiss }), [show, dismiss]);

  const key = current?.key;
  const duration = Math.min(10_000, Math.max(4_000, current?.duration ?? SNACKBAR_DEFAULT_MS));

  useEffect(() => {
    if (key === undefined || paused) return;
    const t = setTimeout(dismiss, duration);
    return () => clearTimeout(t);
  }, [key, paused, duration, dismiss]);

  return (
    <Ctx value={api}>
      {children}
      <div className="visually-hidden" role="status" aria-live="polite" aria-atomic="true" data-testid="snackbar-live">
        {announce}
      </div>
      {current && (
        <div
          key={current.key}
          ref={barRef}
          className="ui-snackbar"
          role="group"
          aria-label="Notification"
          onMouseEnter={() => setPaused(true)}
          onMouseLeave={() => setPaused(false)}
          onFocus={() => setPaused(true)}
          onBlur={() => setPaused(false)}
        >
          <span className="ui-snackbar__text type-body-medium">{current.message}</span>
          <span className="ui-snackbar__end">
            {current.action && (
              <Button
                variant="text"
                className="ui-snackbar__action"
                onClick={() => {
                  current.action?.onClick();
                  dismiss();
                }}
              >
                {current.action.label}
              </Button>
            )}
            <IconButton icon="close" label="Dismiss" className="ui-snackbar__close" onClick={dismiss} />
          </span>
        </div>
      )}
    </Ctx>
  );
}
