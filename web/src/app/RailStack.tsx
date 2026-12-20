import { useLocation, useNavigate } from "@tanstack/react-router";
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, ReactNode, RefObject } from "react";
import { PaneContext } from "./PaneHeader";
import type { PaneInfo } from "./PaneHeader";
import { isTypingTarget } from "./keyboard";
import { atLeast, useBreakpoint } from "./breakpoints";
import { RailToggle } from "./RailToggle";
import { railLayout } from "./railLayout";
import type { LevelMode } from "./railLayout";

export interface RailLevel {
  id: string;
  title: string;
  href: string;
  content: ReactNode;
  backLabel?: string;
  span?: boolean;
}

export interface RailStackProps {
  levels: RailLevel[];
  placeholder?: ReactNode;
  label: string;
}

interface LevelViewProps {
  level: RailLevel;
  mode: LevelMode;
  heading: "h1" | "h2";
  expanded: boolean;
  onToggle: () => void;
  onBack?: () => void;
  backLabel?: string;
}

function LevelView({ level, mode, heading, expanded, onToggle, onBack, backLabel }: LevelViewProps) {
  const bodyId = useId();
  const scroller = useRef<HTMLElement>(null);
  const saved = useRef(0);
  const [scrolled, setScrolled] = useState(false);
  const thin = mode === "thin";
  const shown = mode !== "hidden" && (!thin || expanded);

  useLayoutEffect(() => {
    const el = scroller.current;
    if (el && shown) el.scrollTop = saved.current;
  }, [shown]);

  const pane = useMemo<PaneInfo>(
    () => ({
      role: mode === "detail" ? "detail" : "list",
      level: heading,
      active: shown,
      scrolled,
      onBack,
      backLabel,
    }),
    [mode, heading, shown, scrolled, onBack, backLabel],
  );

  const onScroll = (e: { currentTarget: HTMLElement }) => {
    if (!shown) return;
    saved.current = e.currentTarget.scrollTop;
    setScrolled(e.currentTarget.scrollTop > 0);
  };

  const content = <PaneContext value={pane}>{level.content}</PaneContext>;

  if (thin) {
    return (
      <section className="rail-stack__rail" aria-label={level.title} data-expanded={expanded ? "" : undefined}>
        <RailToggle name={level.title} expanded={expanded} controls={bodyId} shortcut="]" onToggle={onToggle} />
        {!expanded && <span className="rail-stack__rail-title type-label-medium">{level.title}</span>}
        <div id={bodyId} ref={scroller as RefObject<HTMLDivElement>} className="rail-stack__body" hidden={!expanded} onScroll={onScroll}>
          {content}
        </div>
      </section>
    );
  }

  return (
    <section
      ref={scroller}
      className={mode === "detail" ? "rail-stack__detail" : "rail-stack__list"}
      aria-label={mode === "detail" ? "Details" : level.title}
      hidden={mode === "hidden"}
      onScroll={onScroll}
    >
      {content}
    </section>
  );
}

const TRACK: Record<LevelMode, string> = {
  full: "var(--app-list-pane)",
  thin: "var(--app-rail-collapsed)",
  detail: "minmax(0, 1fr)",
  hidden: "",
};

export function RailStack({ levels, placeholder, label }: RailStackProps) {
  const bp = useBreakpoint();
  const two = atLeast(bp, "expanded");
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const [open, setOpen] = useState<{ id: string; at: string } | null>(null);
  const layout = railLayout(levels.length, bp);
  const spanned = levels.length === 1 && !!levels[0]!.span;
  const showPlaceholder = layout.placeholder && placeholder !== undefined && !spanned;
  const detailPane = useMemo<PaneInfo>(
    () => ({ role: "detail", level: "h1", active: true, scrolled: false }),
    [],
  );

  const isOpen = (id: string) => open?.id === id && open.at === pathname;
  const modeOf = (i: number): LevelMode => layout.modes[i] ?? "hidden";
  const innermostThin = layout.modes.lastIndexOf("thin");
  const innermostId = innermostThin >= 0 ? levels[innermostThin]?.id : undefined;

  useEffect(() => {
    if (innermostId === undefined) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "]" || e.ctrlKey || e.metaKey || e.altKey || isTypingTarget(e.target)) return;
      e.preventDefault();
      setOpen((cur) => (cur?.id === innermostId && cur.at === pathname ? null : { id: innermostId, at: pathname }));
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [innermostId, pathname]);

  const trackOf = (l: RailLevel, i: number) => {
    const mode = modeOf(i);
    if (mode === "thin" && isOpen(l.id)) return TRACK.full;
    if (mode === "full" && (!two || spanned)) return TRACK.detail;
    return TRACK[mode];
  };
  const tracks = levels.map(trackOf);
  if (showPlaceholder) tracks.push(TRACK.detail);
  const style: CSSProperties = { gridTemplateColumns: tracks.filter(Boolean).join(" ") };

  return (
    <div className="rail-stack" data-panes={two ? "two" : "one"} aria-label={label} style={style}>
      {levels.map((level, i) => {
        const mode = modeOf(i);
        const prev = levels[i - 1];
        return (
          <LevelView
            key={level.id}
            level={level}
            mode={mode}
            heading={mode === "detail" || levels.length === 1 ? "h1" : "h2"}
            expanded={isOpen(level.id)}
            onToggle={() => setOpen(isOpen(level.id) ? null : { id: level.id, at: pathname })}
            onBack={!two && mode === "detail" && prev ? () => void navigate({ to: prev.href }) : undefined}
            backLabel={level.backLabel ?? (prev ? `Back to ${prev.title}` : undefined)}
          />
        );
      })}
      {showPlaceholder && (
        <section className="rail-stack__detail" aria-label="Details">
          <PaneContext value={detailPane}>
            <div className="rail-stack__placeholder">{placeholder}</div>
          </PaneContext>
        </section>
      )}
    </div>
  );
}
