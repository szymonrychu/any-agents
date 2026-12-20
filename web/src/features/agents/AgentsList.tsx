import { useNavigate, useSearch } from "@tanstack/react-router";
import { useCallback, useMemo, useRef, useState } from "react";
import { useAgents } from "@/api";
import { LoadProblem } from "@/app/LoadProblem";
import { RailDivider, RailNote } from "@/app/RailLane";
import { atLeast, useBreakpoint } from "@/app/breakpoints";
import { Button, Dialog, Menu, MenuItem, RailTile, Select, Skeleton, StateShape } from "@/ui";
import { OFFLINE_REASON, useOnline } from "./Connection";
import { shapeState } from "./lib/format";
import type { GroupId, LayoutNode, ListFilters, SortOrder, StateFilter } from "./lib/listModel";
import { NO_FILTERS, SORT_ORDERS, STATE_FILTERS, agentFromSearch, applyFilters, layoutOf, nextExpiry, sortRoots } from "./lib/listModel";
import { useNow, useNowReaching } from "./lib/now";
import { useAgentRoots } from "./lib/useAgentRoots";
import { useDelayed } from "./lib/useDelayed";
import { useFrozenLayout, useReleaseOnArrival } from "./lib/useFrozenLayout";
import { useInUse } from "./lib/useInUse";

const STARTED_BY = [
  { value: "", label: "Anyone" },
  { value: "person", label: "Me" },
  { value: "webhook", label: "Webhook" },
  { value: "schedule", label: "Schedule" },
  { value: "mcp", label: "MCP" },
];

const below = (n: LayoutNode): LayoutNode[] => n.children.flatMap((c) => [c, ...below(c)]);

/** The agents lane: Start, Filter and Sort, then one tile per agent in the chosen order, new rows behind "N new". */
export function AgentsList({ selectedId, onStart }: { selectedId: string | null; onStart: () => void }) {
  const navigate = useNavigate();
  const { agent: agentRef } = useSearch({ from: "/agents" });
  const searchAgent = agentFromSearch(agentRef);
  const agents = useAgents();
  const online = useOnline();
  const compact = !atLeast(useBreakpoint(), "medium");
  const tick = useNow();

  const [local, setFilters] = useState<Omit<ListFilters, "agent">>({ states: NO_FILTERS.states, startedBy: NO_FILTERS.startedBy, archived: NO_FILTERS.archived });
  const filters = useMemo<ListFilters>(() => ({ ...local, agent: searchAgent }), [local, searchAgent]);
  const [order, setOrder] = useState<SortOrder>("state");
  const [asking, setAsking] = useState(false);

  const wrapRef = useRef<HTMLDivElement | null>(null);
  const scrollerRef = useRef<HTMLElement | null>(null);

  const inUse = useInUse(wrapRef, scrollerRef);
  const { tree: q, past, all } = useAgentRoots(filters.archived);
  const slow = useDelayed(q.isLoading);
  const filtered = useMemo(() => applyFilters(all ?? [], filters), [all, filters]);
  const byId = useMemo(() => new Map(filtered.map((s) => [s.id, s])), [filtered]);
  const expiryAfter = useCallback((at: number) => nextExpiry(filtered, at), [filtered]);
  const now = useNowReaching(tick, expiryAfter);
  const live = useMemo(() => layoutOf(filtered, now), [filtered, now]);
  const { layout, waiting, release } = useFrozenLayout(live, inUse);
  const askForRows = useReleaseOnArrival(past.data, release);

  const roots = useMemo(() => sortRoots(layout, byId, order).filter((r) => byId.has(r.id)), [layout, byId, order]);
  const groupOfRoot = useMemo(() => new Map(layout.groups.flatMap((g) => g.roots.map((r): [string, GroupId] => [r.id, g.group]))), [layout]);
  const opened = selectedId ? roots.find((r) => r.id === selectedId || below(r).some((d) => d.id === selectedId)) : undefined;

  const open = (id: string) => void navigate({ to: "/agents/$sessionId", params: { sessionId: id }, search: (prev) => (prev.agent ? { agent: prev.agent } : {}) });
  const setAgent = (agent: string) => {
    const ns = (agents.data ?? []).find((a) => a.name === agent)?.namespace;
    void navigate({ to: ".", search: (prev) => ({ ...prev, agent: agent ? (ns ? `${ns}/${agent}` : agent) : undefined }), replace: true });
  };
  const setState = (id: StateFilter) => setFilters((f) => ({ ...f, states: f.states.includes(id) ? f.states.filter((x) => x !== id) : [...f.states, id] }));
  const count = filters.states.length + (filters.agent ? 1 : 0) + (filters.startedBy ? 1 : 0);

  const tile = (id: string) => {
    const s = byId.get(id)!;
    return <RailTile key={id} href={`/agents/${encodeURIComponent(id)}`} label={s.title} leading={<StateShape state={shapeState(online ? s.state : "unknown")} size={20} />} selected={id === selectedId} onClick={() => open(id)} />;
  };

  const tiles = roots.flatMap((root, i) => {
    const out = [];
    if (order === "state" && i > 0 && groupOfRoot.get(root.id) !== groupOfRoot.get(roots[i - 1]!.id)) out.push(<RailDivider key={`divider-${root.id}`} />);
    out.push(tile(root.id));
    if (root === opened) for (const d of below(root)) if (byId.has(d.id)) out.push(tile(d.id));
    return out;
  });

  let body;
  if (q.isError && !q.data) {
    body = <LoadProblem what="The agents could not be loaded" error={q.error} onRetry={() => void q.refetch()} />;
  } else if (!q.data) {
    body = slow ? (
      <div className="agents-skeleton" aria-hidden="true">
        {[0, 1, 2, 3, 4].map((i) => (
          <Skeleton key={i} className="agents-skeleton__row" />
        ))}
      </div>
    ) : null;
  } else if ((all?.filter((s) => !s.archived).length ?? 0) === 0) {
    body = <RailNote>No agents yet.</RailNote>;
  } else if (roots.length === 0) {
    body = <RailNote>No agent matches.</RailNote>;
  } else {
    body = tiles;
  }

  const startLabel = online ? "Start an agent" : `Start an agent. ${OFFLINE_REASON}`;

  return (
    <div
      className="agents-lane"
      ref={(el) => {
        wrapRef.current = el;
        scrollerRef.current = el?.parentElement ?? null;
      }}
    >
      {!compact && <RailTile label="Start" aria-label={startLabel} icon="add" disabled={!online} onClick={onStart} />}
      <Menu trigger={<RailTile label="Filter" aria-label={count > 0 ? `Filter, ${count} active` : "Filter"} icon="filter_list" badge={count > 0 ? count : undefined} />}>
        {STATE_FILTERS.map((f) => {
          const on = filters.states.includes(f.id);
          return (
            <MenuItem key={f.id} icon={on ? "check" : undefined} onSelect={() => setState(f.id)}>
              {f.label}
              {on && <span className="visually-hidden"> (on)</span>}
            </MenuItem>
          );
        })}
        <MenuItem
          icon={filters.archived ? "check" : undefined}
          onSelect={() => {
            askForRows();
            setFilters((f) => ({ ...f, archived: !f.archived }));
          }}
        >
          Show archived
          {filters.archived && <span className="visually-hidden"> (on)</span>}
        </MenuItem>
        <MenuItem onSelect={() => setAsking(true)}>Agent and started by</MenuItem>
      </Menu>
      <Menu trigger={<RailTile label="Sort" icon="sort" />}>
        {SORT_ORDERS.map((o) => (
          <MenuItem key={o.id} icon={order === o.id ? "check" : undefined} onSelect={() => setOrder(o.id)}>
            {o.label}
          </MenuItem>
        ))}
      </Menu>
      <RailDivider />
      {waiting.length > 0 && (
        <div className="agents-new">
          <RailTile label={`${waiting.length} new`} onClick={release} />
        </div>
      )}
      {body}
      {past.hasNextPage && (
        <RailTile
          label="Show older"
          disabled={past.isFetchingNextPage}
          onClick={() => {
            askForRows();
            void past.fetchNextPage();
          }}
        />
      )}
      <Dialog
        open={asking}
        onClose={() => setAsking(false)}
        title="Agent and started by"
        actions={
          <Button variant="filled" onClick={() => setAsking(false)}>
            Done
          </Button>
        }
      >
        <Select label="Agent" value={filters.agent} onChange={setAgent} options={[{ value: "", label: "All agents" }, ...(agents.data ?? []).map((a) => ({ value: a.name, label: a.name }))]} />
        <Select label="Started by" value={filters.startedBy} onChange={(startedBy) => setFilters((f) => ({ ...f, startedBy }))} options={STARTED_BY} />
      </Dialog>
    </div>
  );
}
