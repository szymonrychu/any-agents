import { useLocation, useNavigate } from "@tanstack/react-router";
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, ReactNode, RefObject } from "react";
import { IconButton, Tooltip } from "@/ui";
import { PaneContext } from "./PaneHeader";
import type { PaneInfo } from "./PaneHeader";
import { isTypingTarget } from "./keyboard";
import { atLeast, useBreakpoint } from "./breakpoints";
import { railLayout } from "./railLayout";
import type { LevelMode } from "./railLayout";

export interface RailLevel {
  id: string;
  title: string;
  /** Where the back arrow of the next level goes. */
  href: string;
  /** The level's content. Start it with a <PaneHeader />. */
  content: ReactNode;
  /** Label of the back arrow that leaves this level; defaults to the previous level's title. */
  backLabel?: string;
}

export interface RailStackProps {
  /** Open levels, outermost first. The last one is the detail. */
  levels: RailLevel[];
  /** Shown in the detail pane when only one level is open. */
  placeholder?: ReactNode;
  /** Names the stack for assistive technology. */
  label: string;
}

interface LevelViewProps {
  level: RailLevel;
  mode: LevelMode;
  heading: "h1" | "h2";
  first: boolean;
  expanded: boolean;
  onToggle: () => void;
  onBack?: () => void;
  backLabel?: string;
}

function LevelView({ level, mode, heading, first, expanded, onToggle, onBack, backLabel }: LevelViewProps) {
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
      first,
      scrolled,
      onBack,
      backLabel,
    }),
    [mode, heading, shown, first, scrolled, onBack, backLabel],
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
        <Tooltip text={expanded ? `Fold ${level.title}` : `Show ${level.title}`} position="below">
          <IconButton
            icon={expanded ? "menu_open" : "menu"}
            label={expanded ? `Fold ${level.title}` : `Show ${level.title}`}
            aria-expanded={expanded}
            aria-controls={bodyId}
            aria-keyshortcuts="]"
            onClick={onToggle}
          />
        </Tooltip>
        {!expanded && <span className="rail-stack__rail-title type-label-large">{level.title}</span>}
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

/**
 * Nested rails. Levels are lists, each folding into a thin rail with its own hamburger once a deeper level opens,
 * and the last level is the detail. Below 840 px one level shows at a time and the back arrow goes up one level.
 */
export function RailStack({ levels, placeholder, label }: RailStackProps) {
  const bp = useBreakpoint();
  const two = atLeast(bp, "expanded");
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const [open, setOpen] = useState<{ id: string; at: string } | null>(null);
  const layout = railLayout(levels.length, bp);
  const showPlaceholder = layout.placeholder && placeholder !== undefined;
  const firstVisible = layout.modes.findIndex((m) => m !== "hidden");
  const detailPane = useMemo<PaneInfo>(
    () => ({ role: "detail", level: "h1", active: true, first: false, scrolled: false }),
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

  const tracks = levels.map((l, i) => (modeOf(i) === "thin" && isOpen(l.id) ? TRACK.full : TRACK[modeOf(i)]));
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
            first={i === firstVisible}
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
