import { useVirtualizer } from "@tanstack/react-virtual";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { Session } from "@/api";
import { Button } from "@/ui";
import type { TranscriptRow } from "./lib/transcript";
import { RowView } from "./TranscriptRows";
import type { RowContext } from "./TranscriptRows";

/** Above this many rows the transcript is virtual. */
export const TRANSCRIPT_VIRTUAL_ABOVE = 60;
/** Distance from the end, in px, under which the view counts as following. */
const FOLLOW_NEAR = 24;
/** Distance from the end past which a scroll up stops following. */
const FOLLOW_LEAVE = 64;

export interface TranscriptViewProps {
  rows: TranscriptRow[];
  agent: string;
  sessions: ReadonlyMap<string, Session>;
  now: number;
  unknown: boolean;
  subagents: ReadonlyMap<string, string>;
  hasOlder: boolean;
  loadingOlder: boolean;
  loadOlder: () => Promise<void>;
  /** Scroll to this row and focus it (the error a failed run ends with). */
  focusRowId?: string | null;
}

/** The activity: virtual, follows the end, stops following when scrolled up, and says what came while away. */
export function TranscriptView({ rows, agent, sessions, now, unknown, subagents, hasOlder, loadingOlder, loadOlder, focusRowId }: TranscriptViewProps) {
  const scroller = useRef<HTMLDivElement>(null);
  const [following, setFollowing] = useState(!focusRowId);
  const [leftAt, setLeftAt] = useState<number | null>(null);
  const [openRuns, setOpenRuns] = useState<ReadonlySet<string>>(() => new Set());
  const [openCalls, setOpenCalls] = useState<ReadonlySet<string>>(() => new Set());
  const pendingFocus = useRef<string | null>(focusRowId ?? null);
  const lastTop = useRef(0);
  const prepend = useRef<{ first: string | undefined; count: number; height: number; top: number } | null>(null);

  const virtual = rows.length > TRANSCRIPT_VIRTUAL_ABOVE;
  // The virtualizer returns functions that change; nothing here is memoized on them.
  // eslint-disable-next-line react-hooks/incompatible-library
  const virt = useVirtualizer({
    count: virtual ? rows.length : 0,
    getScrollElement: () => scroller.current,
    estimateSize: () => 96,
    overscan: 8,
    getItemKey: (i) => rows[i]?.id ?? i,
  });

  const toggle = (set: ReadonlySet<string>, id: string) => {
    const n = new Set(set);
    if (n.has(id)) n.delete(id);
    else n.add(id);
    return n;
  };
  const ctx: RowContext = useMemo(
    () => ({
      now,
      agent,
      sessions,
      unknown,
      subagents,
      openRuns,
      openCalls,
      toggleRun: (id) => setOpenRuns((s) => toggle(s, id)),
      toggleCall: (id) => setOpenCalls((s) => toggle(s, id)),
    }),
    [now, agent, sessions, unknown, subagents, openRuns, openCalls],
  );

  const onScroll = () => {
    const el = scroller.current;
    if (!el) return;
    const dist = el.scrollHeight - el.scrollTop - el.clientHeight;
    // Content that grows or a view that shrinks moves the end away without the person moving; only a scroll up leaves.
    const up = el.scrollTop < lastTop.current - 1;
    lastTop.current = el.scrollTop;
    if (dist <= FOLLOW_NEAR) {
      if (!following) setFollowing(true);
      if (leftAt !== null) setLeftAt(null);
    } else if (dist > FOLLOW_LEAVE && following && up) {
      setFollowing(false);
      setLeftAt(rows.length);
    }
    if (el.scrollTop < 320 && hasOlder && !loadingOlder) {
      prepend.current = { first: rows[0]?.id, count: rows.length, height: el.scrollHeight, top: el.scrollTop };
      void loadOlder();
    }
  };

  // Follow mode: stick to the end after every change of content or size.
  useLayoutEffect(() => {
    const el = scroller.current;
    if (el && following) {
      // A scroll up whose event has not come yet must not be undone by a render in between
      if (el.scrollTop < lastTop.current - 1 && el.scrollHeight - el.scrollTop - el.clientHeight > FOLLOW_LEAVE) return;
      el.scrollTop = el.scrollHeight;
      // Its scroll event may arrive late; without this a scroll up right after looks like no movement
      lastTop.current = el.scrollTop;
    }
  });

  // The on-screen keyboard shrinks the view without a render; following keeps the end in view.
  // (A resize observer here makes some engines report resize loops.)
  useEffect(() => {
    const el = scroller.current;
    const vv = window.visualViewport;
    if (!el || !following || !vv) return;
    const stick = () => {
      el.scrollTop = el.scrollHeight;
    };
    vv.addEventListener("resize", stick);
    return () => vv.removeEventListener("resize", stick);
  }, [following]);

  // Older rows arrived above: keep the row the person was looking at where it was.
  useLayoutEffect(() => {
    const p = prepend.current;
    const el = scroller.current;
    if (!p || !el || rows[0]?.id === p.first || rows.length <= p.count) return;
    prepend.current = null;
    if (following) return;
    if (virtual) virt.scrollToIndex(rows.length - p.count, { align: "start" });
    else el.scrollTop = p.top + (el.scrollHeight - p.height);
  });

  // Bring a wanted row into view and focus it, once.
  useEffect(() => {
    const id = pendingFocus.current;
    if (!id) return;
    const el = scroller.current?.querySelector<HTMLElement>(`[data-row-id="${CSS.escape(id)}"]`);
    if (el) {
      el.scrollIntoView({ block: "center" });
      el.focus({ preventScroll: true });
      pendingFocus.current = null;
    } else if (virtual) {
      const i = rows.findIndex((r) => r.id === id);
      if (i >= 0) virt.scrollToIndex(i, { align: "center" });
    }
  });

  const jump = () => {
    const el = scroller.current;
    if (el) el.scrollTop = el.scrollHeight;
    setFollowing(true);
    setLeftAt(null);
  };
  const missed = leftAt === null ? 0 : Math.max(0, rows.length - leftAt);

  return (
    <div className="transcript">
      <div className="transcript__scroll" ref={scroller} onScroll={onScroll} data-testid="transcript" tabIndex={-1} role="log" aria-label="Activity" aria-live="off">
        {hasOlder && (
          <div className="transcript__older">
            <Button variant="text" disabled={loadingOlder} onClick={() => void loadOlder()}>
              {loadingOlder ? "Loading" : "Load earlier activity"}
            </Button>
          </div>
        )}
        {virtual ? (
          <div className="transcript__list" style={{ height: virt.getTotalSize() }} data-virtual="">
            {virt.getVirtualItems().map((v) => {
              const row = rows[v.index];
              if (!row) return null;
              return (
                <div key={v.key} data-index={v.index} data-row-kind={row.kind} ref={virt.measureElement} className="transcript__item transcript__item--virtual" style={{ transform: `translateY(${v.start}px)` }}>
                  <RowView row={row} ctx={ctx} />
                </div>
              );
            })}
          </div>
        ) : (
          <div className="transcript__list">
            {rows.map((row) => (
              <div key={row.id} data-row-kind={row.kind} className="transcript__item">
                <RowView row={row} ctx={ctx} />
              </div>
            ))}
          </div>
        )}
      </div>
      {!following && (
        <div className="transcript__jump">
          <Button variant="tonal" icon="expand_more" onClick={jump}>
            {missed > 0 ? `Jump to latest, ${missed} new` : "Jump to latest"}
          </Button>
        </div>
      )}
    </div>
  );
}
