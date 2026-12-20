import { useCallback, useMemo, useState } from "react";
import type { Session } from "@/api";
import { usePastSessions, useSessions } from "@/api";
import { activeRoots, applyFilters, layoutOf, mergePast, nextExpiry, NO_FILTERS } from "./listModel";
import { useNow, useNowReaching } from "./now";

/** The live tree and the finished roots, merged: what the list and the tab strip both read. */
export function useAgentRoots(archived: boolean) {
  const tree = useSessions();
  const past = usePastSessions(archived);
  const pastRoots = useMemo(() => past.data?.pages.flatMap((p) => p.sessions), [past.data]);
  const all = useMemo(() => (tree.data ? mergePast(tree.data, pastRoots ?? []) : undefined), [tree.data, pastRoots]);
  return { tree, past, all };
}

/** The sessions shown as tabs: every active root, plus the open one while the route stays on it after it went idle. */
export function useActiveTabs(selectedId: string | null): Session[] {
  const { all } = useAgentRoots(false);
  const tick = useNow();
  const visible = useMemo(() => applyFilters(all ?? [], NO_FILTERS), [all]);
  const expiryAfter = useCallback((at: number) => nextExpiry(visible, at), [visible]);
  const now = useNowReaching(tick, expiryAfter);
  const roots = useMemo(() => activeRoots(layoutOf(visible, now)).map((r) => r.id), [visible, now]);
  const selectedActive = selectedId !== null && roots.includes(selectedId);
  const [pinned, setPinned] = useState<string | null>(null);

  const nextPinned = selectedActive ? selectedId : pinned === selectedId ? pinned : null;
  if (nextPinned !== pinned) setPinned(nextPinned);

  return useMemo(() => {
    const ids = pinned !== null && pinned === selectedId && !selectedActive ? [...roots, pinned] : roots;
    const byId = new Map((all ?? []).map((s) => [s.id, s]));
    return ids.flatMap((id) => byId.get(id) ?? []);
  }, [roots, pinned, selectedId, selectedActive, all]);
}
