import { useCallback, useMemo, useState } from "react";
import type { Session } from "@/api";
import { usePastSessions, useSessions } from "@/api";
import { activeRoots, applyFilters, layoutOf, mergePast, nextExpiry, NO_FILTERS } from "./listModel";
import { useNow, useNowReaching } from "./now";

export function useAgentRoots(archived: boolean) {
  const tree = useSessions();
  const past = usePastSessions(archived);
  const pastRoots = useMemo(() => past.data?.pages.flatMap((p) => p.sessions), [past.data]);
  const all = useMemo(() => (tree.data ? mergePast(tree.data, pastRoots ?? []) : undefined), [tree.data, pastRoots]);
  return { tree, past, all };
}

export function useActiveTabs(selectedId: string | null): Session[] {
  const { all } = useAgentRoots(false);
  const tick = useNow();
  const visible = useMemo(() => applyFilters(all ?? [], NO_FILTERS), [all]);
  const expiryAfter = useCallback((at: number) => nextExpiry(visible, at), [visible]);
  const now = useNowReaching(tick, expiryAfter);
  const roots = useMemo(() => activeRoots(layoutOf(visible, now)).map((r) => r.id), [visible, now]);
  const selectedActive = selectedId !== null && roots.includes(selectedId);
  const byId = useMemo(() => new Map((all ?? []).map((s) => [s.id, s])), [all]);
  const [pinned, setPinned] = useState<Session | null>(null);

  const nextPinned = selectedActive ? (byId.get(selectedId) ?? null) : pinned?.id === selectedId ? (byId.get(pinned.id) ?? pinned) : null;
  if (nextPinned !== pinned) setPinned(nextPinned);

  return useMemo(() => {
    const rows = roots.flatMap((id) => byId.get(id) ?? []);
    return pinned !== null && pinned.id === selectedId && !selectedActive ? [...rows, byId.get(pinned.id) ?? pinned] : rows;
  }, [roots, pinned, selectedId, selectedActive, byId]);
}
