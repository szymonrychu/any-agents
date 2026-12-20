import type { ReactNode } from "react";
import { RailStack } from "./RailStack";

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
 * Material canonical list-detail, the two-level form of RailStack. Two panes from 840 px (list 360, or 412 from 1440 px, gap 24).
 * Below that one pane: the list, or the detail with a back arrow in its PaneHeader. The list is never unmounted.
 */
export function ListDetail({ list, detail, hasSelection, backTo, listLabel, placeholder, backLabel = "Back to the list" }: ListDetailProps) {
  const listLevel = { id: "list", kind: "list" as const, title: listLabel, href: backTo, content: list };
  return (
    <RailStack
      label={listLabel}
      placeholder={placeholder}
      levels={hasSelection ? [listLevel, { id: "detail", kind: "detail" as const, title: "Details", href: backTo, content: detail, backLabel }] : [listLevel]}
    />
  );
}
