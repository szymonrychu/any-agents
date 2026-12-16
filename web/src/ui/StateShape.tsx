import { useEffect, useRef } from "react";
import type { CommonProps } from "./common";

export type AgentState = "working" | "needs-you" | "queued" | "paused" | "done" | "failed" | "stopped" | "unknown";

export const STATE_LABELS: Record<AgentState, string> = {
  working: "Working",
  "needs-you": "Needs you",
  queued: "Waiting in queue",
  paused: "Paused",
  done: "Done",
  failed: "Failed",
  stopped: "Stopped",
  unknown: "Unknown",
};

const KNOWN = new Set<string>(Object.keys(STATE_LABELS));

/** Unknown values from the server become "unknown" instead of crashing. */
export function toAgentState(value: string | null | undefined): AgentState {
  return value && KNOWN.has(value) ? (value as AgentState) : "unknown";
}

export type StateShapeSize = 20 | 24 | 40;

export interface StateShapeProps extends CommonProps {
  state: AgentState | string;
  size?: StateShapeSize;
  /** Overrides the accessible name. Defaults to the state name. */
  label?: string;
  /** Decorative: the state is named in text next to it. */
  decorative?: boolean;
}

/** Closed polar curve r(theta), sampled to a path in a 24 x 24 box. */
function polar(r: (theta: number) => number, points = 96): string {
  let d = "";
  for (let i = 0; i < points; i++) {
    const t = (i / points) * Math.PI * 2;
    const rr = r(t) * 10.5;
    const x = 12 + rr * Math.cos(t - Math.PI / 2);
    const y = 12 + rr * Math.sin(t - Math.PI / 2);
    d += `${i === 0 ? "M" : "L"}${x.toFixed(2)} ${y.toFixed(2)}`;
  }
  return `${d}Z`;
}

/** The cookie of the Material loading indicator: nine soft lobes that slowly change. */
export function cookiePath(time: number): string {
  const s = time / 1000;
  const lobes = 0.075 * (0.65 + 0.35 * Math.sin(s * 0.9));
  const wobble = 0.045 * Math.sin(s * 0.55 + 1);
  return polar((t) => 0.9 + lobes * Math.cos(9 * t + s * 0.8) + wobble * Math.cos(6 * t - s * 0.5));
}

const SUNNY = polar((t) => 0.86 + 0.14 * Math.cos(8 * t), 128);
const GEM = "M12 1.5c1.2 0 2.2.5 3 1.3l6.2 6.2c.8.8 1.3 1.8 1.3 3s-.5 2.2-1.3 3l-6.2 6.2c-.8.8-1.8 1.3-3 1.3s-2.2-.5-3-1.3L2.8 15c-.8-.8-1.3-1.8-1.3-3s.5-2.2 1.3-3L9 2.8c.8-.8 1.8-1.3 3-1.3Z";

// Registers every working shape in one animation frame loop.
const live = new Set<SVGPathElement>();
let raf = 0;
function tick(now: number) {
  const d = cookiePath(now);
  live.forEach((p) => p.setAttribute("d", d));
  raf = live.size ? requestAnimationFrame(tick) : 0;
}
function register(p: SVGPathElement) {
  live.add(p);
  if (!raf && typeof requestAnimationFrame === "function") raf = requestAnimationFrame(tick);
  return () => {
    live.delete(p);
  };
}

function Working() {
  const ref = useRef<SVGPathElement>(null);
  useEffect(() => (ref.current ? register(ref.current) : undefined), []);
  return <path ref={ref as never} d={cookiePath(0)} className="state-shape__fill" />;
}

function Glyph({ state }: { state: AgentState }) {
  switch (state) {
    case "working":
      return <Working />;
    case "needs-you":
      return (
        <>
          <path d={SUNNY} className="state-shape__fill" />
          <circle cx="12" cy="9.4" r="2.5" className="state-shape__glyph" />
          <path d="M7.4 16.6c0-2.2 2.1-3.6 4.6-3.6s4.6 1.4 4.6 3.6c0 .5-.4.8-.8.8H8.2c-.4 0-.8-.3-.8-.8Z" className="state-shape__glyph" />
        </>
      );
    case "queued":
      return <circle cx="12" cy="12" r="8.5" className="state-shape__ring" />;
    case "paused":
      return <rect x="2.5" y="7.5" width="19" height="9" rx="4.5" className="state-shape__fill state-shape__outlined" />;
    case "done":
      return (
        <>
          <circle cx="12" cy="12" r="10" className="state-shape__fill state-shape__outlined" />
          <path d="m7.4 12.4 3.2 3.2 6-6.4" className="state-shape__stroke" />
        </>
      );
    case "failed":
      return (
        <>
          <path d={GEM} className="state-shape__fill state-shape__outlined" />
          <path d="M12 7v6.2" className="state-shape__stroke" />
          <circle cx="12" cy="16.6" r="1.25" className="state-shape__glyph" />
        </>
      );
    case "stopped":
      return <rect x="3.5" y="3.5" width="17" height="17" rx="4" className="state-shape__fill state-shape__outlined" />;
    default:
      return <circle cx="12" cy="12" r="8.5" className="state-shape__dashed" />;
  }
}

/** Each agent state has its own shape. Readable without color and at 20 px. */
export function StateShape({ state, size = 24, label, decorative, className, ...rest }: StateShapeProps) {
  const s = toAgentState(state);
  const name = label ?? STATE_LABELS[s];
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      className={["state-shape", `state-shape--${s}`, s === "working" ? "keep-motion" : "", s === "needs-you" ? "state-shape--pulse" : "", className]
        .filter(Boolean)
        .join(" ")}
      role={decorative ? undefined : "img"}
      aria-label={decorative ? undefined : name}
      aria-hidden={decorative ? true : undefined}
      focusable="false"
      data-state={s}
      {...rest}
    >
      <Glyph state={s} />
    </svg>
  );
}
