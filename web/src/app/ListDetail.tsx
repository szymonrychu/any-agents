import type { ReactNode } from "react";
import { RailStack } from "./RailStack";

export interface ListDetailProps {
  /** The lane content: RailTiles. It scrolls on its own and keeps its place when a detail is open. */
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

/** List-detail, the two-level form of RailStack: the list is a lane of tiles, the detail sits beside it. The list is never unmounted. */
export function ListDetail({ list, detail, hasSelection, backTo, listLabel, placeholder, backLabel = "Back to the list" }: ListDetailProps) {
  const listLevel = { id: "list", kind: "lane" as const, title: listLabel, href: backTo, content: list };
  return (
    <RailStack
      label={listLabel}
      placeholder={placeholder}
      levels={hasSelection ? [listLevel, { id: "detail", kind: "detail" as const, title: "Details", href: backTo, content: detail, backLabel }] : [listLevel]}
    />
  );
}
