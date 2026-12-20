import { useNavigate } from "@tanstack/react-router";
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import type { CSSProperties, ReactNode, RefObject } from "react";
import { PaneContext, PaneHeader } from "./PaneHeader";
import type { PaneInfo } from "./PaneHeader";
import { atLeast, useBreakpoint } from "./breakpoints";
import { RailLane } from "./RailLane";
import { MAIN_RAIL_ID, RailToggle } from "./RailToggle";
import { railLayout } from "./railLayout";
import type { LevelKind, LevelMode } from "./railLayout";
import { useShellApi, useShellView } from "./shellContext";

export interface RailLevel {
  id: string;
  kind: LevelKind;
  title: string;
  href: string;
  content: ReactNode;
  backLabel?: string;
}

export interface RailStackProps {
  levels: RailLevel[];
  placeholder?: ReactNode;
  placeholderBelowLane?: boolean;
  label: string;
}

interface LevelViewProps {
  level: RailLevel;
  mode: LevelMode;
  heading: "h1" | "h2";
  /** A lane that fills a window without a detail names the page in the top app bar. */
  headed?: string;
  toggle?: ReactNode;
  modal?: boolean;
  tail?: ReactNode;
  onBack?: () => void;
  backLabel?: string;
}

function LevelView({ level, mode, heading, headed, toggle, modal, tail, onBack, backLabel }: LevelViewProps) {
  const scroller = useRef<HTMLElement>(null);
  const saved = useRef(0);
  const [scrolled, setScrolled] = useState(false);
  const shown = mode !== "hidden";

  useLayoutEffect(() => {
    const el = scroller.current;
    if (el && shown) el.scrollTop = saved.current;
  }, [shown]);

  const pane = useMemo<PaneInfo>(
    () => ({
      role: mode === "detail" ? "detail" : "list",
      level: heading,
      active: shown && !modal,
      scrolled,
      onBack,
      backLabel,
    }),
    [mode, heading, shown, modal, scrolled, onBack, backLabel],
  );

  const onScroll = (e: { currentTarget: HTMLElement }) => {
    if (!shown) return;
    saved.current = e.currentTarget.scrollTop;
    setScrolled(e.currentTarget.scrollTop > 0);
  };

  const content = (
    <PaneContext value={pane}>
      {headed && <PaneHeader title={headed} />}
      {level.content}
      {tail}
    </PaneContext>
  );

  if (level.kind === "lane") {
    return (
      <RailLane title={level.title} header={toggle} hidden={mode === "hidden"} bodyRef={scroller as RefObject<HTMLDivElement>} onScroll={onScroll}>
        {content}
      </RailLane>
    );
  }

  return (
    <section
      ref={scroller}
      className="rail-stack__detail"
      aria-label="Details"
      hidden={mode === "hidden"}
      onScroll={onScroll}
    >
      {content}
    </section>
  );
}

export function RailStack({ levels, placeholder, placeholderBelowLane, label }: RailStackProps) {
  const bp = useBreakpoint();
  const two = atLeast(bp, "expanded");
  const lanesOn = atLeast(bp, "medium");
  const navigate = useNavigate();
  const shell = useShellApi();
  const { railsExpanded, modalEl } = useShellView();
  const stackId = useId();
  const kinds = levels.map((l) => l.kind);
  const layout = railLayout(kinds, bp, railsExpanded);
  const laneCount = kinds.filter((k) => k === "lane").length;
  const onlyLanes = laneCount === levels.length;
  const hasDetail = kinds.includes("detail");
  const showPlaceholder = layout.placeholder && placeholder !== undefined;
  const detailPane = useMemo<PaneInfo>(
    () => ({ role: "detail", level: "h1", active: true, scrolled: false }),
    [],
  );
  const innermost = kinds.lastIndexOf("lane");
  const modalLanes = bp === "compact" && modalEl ? modalEl : null;

  useEffect(() => (laneCount > 0 ? shell?.claimLanes(laneCount) : undefined), [shell, laneCount]);

  const trackOf = (mode: LevelMode) => {
    if (mode === "lane") return lanesOn ? "var(--app-rail-width)" : "minmax(0, 1fr)";
    if (mode === "detail") return "minmax(0, 1fr)";
    return "";
  };
  const tracks = layout.modes.map(trackOf);
  if (showPlaceholder) tracks.push("minmax(0, 1fr)");
  const style: CSSProperties = { gridTemplateColumns: tracks.filter(Boolean).join(" ") };

  return (
    <div id={stackId} className="rail-stack" data-panes={two ? "two" : "one"} aria-label={label} style={style}>
      {levels.map((level, i) => {
        const mode = layout.modes[i] ?? "hidden";
        const prev = levels[i - 1];
        const alone = !lanesOn && !hasDetail && i === innermost && mode === "lane";
        const toggle =
          lanesOn && i === innermost && shell ? (
            <RailToggle name="Navigation" expanded={railsExpanded} controls={`${MAIN_RAIL_ID} ${stackId}`} shortcut="[" onToggle={shell.toggleRails} />
          ) : undefined;
        return (
          <LevelView
            key={level.id}
            level={level}
            mode={mode}
            heading={mode === "detail" || levels.length === 1 ? "h1" : "h2"}
            headed={alone ? (i === 0 ? label : level.title) : undefined}
            toggle={toggle}
            tail={!lanesOn && !hasDetail && i === innermost && placeholderBelowLane ? placeholder : undefined}
            onBack={level.backLabel && (mode === "detail" || alone) && prev && layout.modes[i - 1] === "hidden" ? () => void navigate({ to: prev.href }) : undefined}
            backLabel={level.backLabel}
          />
        );
      })}
      {modalLanes &&
        levels.map((level) =>
          level.kind === "lane" ? createPortal(<LevelView key={level.id} level={level} mode="lane" heading="h2" modal />, modalLanes, level.id) : null,
        )}
      {showPlaceholder && (
        <section className="rail-stack__detail" aria-label="Details">
          <PaneContext value={detailPane}>
            {onlyLanes && <PaneHeader title={label} />}
            <div className="rail-stack__placeholder">{placeholder}</div>
          </PaneContext>
        </section>
      )}
    </div>
  );
}
