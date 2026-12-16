import { useMemo, useState } from "react";
import type { Layout } from "./listModel";
import { newIds } from "./listModel";

export interface FrozenLayout {
  layout: Layout;
  /** ids of rows that wait behind "N new" */
  waiting: string[];
  /** show the waiting rows now */
  release: () => void;
}

/**
 * Nothing moves under a finger. While the list is in use the order and the groups stay as they were when
 * use began: rows update in place, new rows (and rows that would change group) wait behind "N new".
 */
export function useFrozenLayout(live: Layout, inUse: boolean): FrozenLayout {
  const [frozen, setFrozen] = useState<Layout | null>(null);
  // Derived state, set while rendering: freeze when use begins, thaw when it ends.
  if (inUse && frozen === null) setFrozen(live);
  else if (!inUse && frozen !== null) setFrozen(null);

  const shown = inUse && frozen ? frozen : live;
  const waiting = useMemo(() => (inUse && frozen ? newIds(live, frozen) : []), [inUse, frozen, live]);
  return { layout: shown, waiting, release: () => setFrozen(live) };
}
