import { useNavigate } from "@tanstack/react-router";
import { useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { PaneContext } from "./PaneHeader";
import type { PaneInfo } from "./PaneHeader";
import { atLeast, useBreakpoint } from "./breakpoints";

export interface ListDetailProps {
  /** The list pane. Start it with a <PaneHeader />. It scrolls on its own and keeps its place when a detail is open. */
  list: ReactNode;
  /** The detail pane, usually <Outlet />. Start it with a <PaneHeader />. Only rendered when something is selected. */
  detail: ReactNode;
  hasSelection: boolean;
  /** Where the back arrow goes on one pane. */
  backTo: string;
  /** Names the list pane for assistive technology. */
  listLabel: string;
  /** Shown in the detail pane of two panes when nothing is selected. */
  placeholder: ReactNode;
  /** Accessible label of the back arrow. */
  backLabel?: string;
}

/**
 * Material canonical list-detail. Two panes from 840 px (list 360, or 412 from 1440 px, gap 24).
 * Below that one pane: the list, or the detail with a back arrow in its PaneHeader. The list is never unmounted.
 */
export function ListDetail({ list, detail, hasSelection, backTo, listLabel, placeholder, backLabel = "Back to the list" }: ListDetailProps) {
  const bp = useBreakpoint();
  const two = atLeast(bp, "expanded");
  const navigate = useNavigate();
  const listRef = useRef<HTMLElement>(null);
  const saved = useRef(0);
  const [listScrolled, setListScrolled] = useState(false);
  const [detailScrolled, setDetailScrolled] = useState(false);
  const hiddenList = !two && hasSelection;

  // A hidden element forgets its scroll offset; keep it and put it back.
  useLayoutEffect(() => {
    const el = listRef.current;
    if (el && !hiddenList) el.scrollTop = saved.current;
  }, [hiddenList]);

  const listPane = useMemo<PaneInfo>(
    () => ({ role: "list", level: hasSelection && two ? "h2" : "h1", active: !hiddenList, first: true, scrolled: listScrolled }),
    [hasSelection, two, hiddenList, listScrolled],
  );
  const detailPane = useMemo<PaneInfo>(
    () => ({
      role: "detail",
      level: "h1",
      active: true,
      first: false,
      scrolled: detailScrolled,
      onBack: two ? undefined : () => void navigate({ to: backTo }),
      backLabel,
    }),
    [two, detailScrolled, navigate, backTo, backLabel],
  );

  return (
    <div className="list-detail" data-panes={two ? "two" : "one"}>
      <section
        ref={listRef}
        className="list-detail__list"
        aria-label={listLabel}
        hidden={hiddenList}
        onScroll={(e) => {
          if (hiddenList) return;
          saved.current = e.currentTarget.scrollTop;
          setListScrolled(e.currentTarget.scrollTop > 0);
        }}
      >
        <PaneContext value={listPane}>{list}</PaneContext>
      </section>
      {(two || hasSelection) && (
        <section className="list-detail__detail" aria-label="Details" onScroll={(e) => setDetailScrolled(e.currentTarget.scrollTop > 0)}>
          <PaneContext value={detailPane}>
            {hasSelection ? detail : <div className="list-detail__placeholder">{placeholder}</div>}
          </PaneContext>
        </section>
      )}
    </div>
  );
}
