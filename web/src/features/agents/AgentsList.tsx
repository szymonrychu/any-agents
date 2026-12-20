import { useNavigate, useSearch } from "@tanstack/react-router";
import { useVirtualizer } from "@tanstack/react-virtual";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, KeyboardEvent as ReactKeyboardEvent } from "react";
import type { Session } from "@/api";
import { useAgents, usePastSessions, useSessions } from "@/api";
import { AssistChip, Button, FilterChip, FilterChipSet, Icon, SearchField, Select, Skeleton, StateShape } from "@/ui";
import { useOnline } from "./Connection";
import { LoadProblem } from "@/app/LoadProblem";
import { StateMessage } from "./StateMessage";
import { age, shapeState, stateWord } from "./lib/format";
import type { Expansion, GroupId, ListFilters, Row, StateFilter } from "./lib/listModel";
import { GROUP_LABEL, NO_FILTERS, STATE_FILTERS, agentFromSearch, applyFilters, belowText, flatten, isFiltering, layoutOf, mergePast, nextExpiry, rowLine } from "./lib/listModel";
import { useNow, useNowReaching } from "./lib/now";
import { useDelayed } from "./lib/useDelayed";
import { useFrozenLayout, useReleaseOnArrival } from "./lib/useFrozenLayout";
import { useInUse } from "./lib/useInUse";

/** Above this many rows the list is virtual. */
export const VIRTUAL_ABOVE = 100;
const ROW_ESTIMATE = 80;

const STARTED_BY = [
  { value: "", label: "Anyone" },
  { value: "person", label: "Me" },
  { value: "webhook", label: "Webhook" },
  { value: "schedule", label: "Schedule" },
  { value: "mcp", label: "MCP" },
];

interface RowViewProps {
  row: Row;
  session: Session | undefined;
  count: number;
  selected: boolean;
  active: boolean;
  now: number;
  unknown: boolean;
  onToggle: (row: Row) => void;
  onOpen: (id: string) => void;
}

function RowView({ row, session, count, selected, active, now, unknown, onToggle, onOpen }: RowViewProps) {
  const common = {
    role: "treeitem" as const,
    "aria-level": row.level,
    "aria-setsize": row.setSize,
    "aria-posinset": row.pos,
    "aria-expanded": row.kind === "group" || row.hasChildren ? row.expanded : undefined,
    tabIndex: active ? 0 : -1,
    "data-row-key": row.key,
  };
  if (row.kind === "group") {
    const group = row.id as GroupId;
    return (
      <div {...common} className="agent-group type-title-small" data-group={group} onClick={() => onToggle(row)}>
        <Icon name={row.expanded ? "expand_more" : "chevron_right"} />
        <span>
          {GROUP_LABEL[group]} ({count})
        </span>
      </div>
    );
  }
  if (!session) return null;
  const state = unknown ? "unknown" : session.state;
  const word = stateWord(state);
  return (
    <div
      {...common}
      aria-selected={selected}
      className="agent-row"
      data-selected={selected ? "" : undefined}
      data-state={state}
      data-session-id={session.id}
      style={{ "--agent-depth": row.level - 2 } as CSSProperties}
      onClick={() => onOpen(session.id)}
    >
      <span
        className="agent-row__expander"
        aria-hidden="true"
        onClick={(e) => {
          if (!row.hasChildren) return;
          e.stopPropagation();
          onToggle(row);
        }}
      >
        {row.hasChildren && <Icon name={row.expanded ? "expand_more" : "chevron_right"} />}
      </span>
      <StateShape state={shapeState(state)} size={24} decorative />
      <span className="agent-row__text">
        <span className="agent-row__title type-body-medium">
          <span className="visually-hidden">{word}. </span>
          {session.title}
        </span>
        <span className="agent-row__line type-body-medium">
          <span className="agent-row__agent">{session.agent}</span>
          <span className="agent-row__live">{unknown ? "State not known" : rowLine(session)}</span>
        </span>
        {row.below && (
          <span className="agent-row__below type-label-medium">
            <StateShape state={shapeState(unknown ? "unknown" : row.below.urgent)} size={20} decorative />
            {belowText(row.below)}
          </span>
        )}
      </span>
      <span className="agent-row__age type-label-medium">{age(session.updatedAt, now)}</span>
    </div>
  );
}

interface StateChipsProps {
  filters: ListFilters;
  moreOpen: boolean;
  onMore: () => void;
  onState: (id: StateFilter, on: boolean) => void;
  onClear: () => void;
  /** Receives the state chips that do not fit the row, to show them in the more-filters panel. */
  onOverflow: (ids: StateFilter[]) => void;
}

/** One row as wide as the search field: the state chips that fit, then "More filters". The rest move into the panel. */
function StateChips({ filters, moreOpen, onMore, onState, onClear, onOverflow }: StateChipsProps) {
  const ref = useRef<HTMLDivElement>(null);
  const widths = useRef(new Map<string, number>());
  const [fit, setFit] = useState(STATE_FILTERS.length);
  const [tick, remeasure] = useState(0);
  const filtering = isFiltering(filters);

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || el.clientWidth === 0) return;
    const chips = [...el.querySelectorAll<HTMLElement>("m3e-filter-chip, m3e-assist-chip")];
    chips.forEach((c, i) => {
      const key = i < fit ? STATE_FILTERS[i]!.id : i === fit ? "more" : "clear";
      if (c.offsetWidth > 0) widths.current.set(key, c.offsetWidth);
    });
    if (STATE_FILTERS.some((f) => !widths.current.has(f.id)) || !widths.current.has("more")) return;
    const gap = parseFloat(getComputedStyle(el).columnGap) || 0;
    const avail = el.clientWidth - (widths.current.get("more") ?? 0) - (filtering ? gap + (widths.current.get("clear") ?? 0) : 0) - gap;
    let used = 0;
    let n = 0;
    for (const f of STATE_FILTERS) {
      const w = widths.current.get(f.id);
      if (w === undefined || used + w > avail) break;
      used += w + gap;
      n += 1;
    }
    if (n !== fit) setFit(n);
  }, [fit, filtering, tick]);

  // Chips change width after a render (a selected one gains a check mark, fonts load) and the row itself resizes.
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    let frame = 0;
    const ro = new ResizeObserver(() => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => remeasure((t) => t + 1));
    });
    ro.observe(el);
    el.querySelectorAll("m3e-filter-chip, m3e-assist-chip").forEach((c) => ro.observe(c));
    return () => {
      cancelAnimationFrame(frame);
      ro.disconnect();
    };
  });
  useEffect(() => {
    void document.fonts?.ready.then(() => setFit(STATE_FILTERS.length));
  }, []);
  useEffect(() => {
    onOverflow(STATE_FILTERS.slice(fit).map((f) => f.id));
  }, [fit, onOverflow]);

  const hidden =
    STATE_FILTERS.slice(fit).filter((f) => filters.states.includes(f.id)).length + (filters.agent ? 1 : 0) + (filters.startedBy ? 1 : 0);
  const moreLabel = moreOpen ? "Fewer filters" : hidden > 0 ? `More filters (${hidden})` : "More filters";

  return (
    <div className="agents-chips" ref={ref}>
      {fit > 0 && (
        <FilterChipSet label="Show only">
          {STATE_FILTERS.slice(0, fit).map((f) => (
            <FilterChip key={f.id} selected={filters.states.includes(f.id)} onSelectedChange={(on) => onState(f.id, on)}>
              {f.label}
            </FilterChip>
          ))}
        </FilterChipSet>
      )}
      {hidden > 0 && !moreOpen ? (
        <FilterChip selected icon="filter_list" aria-expanded={moreOpen} aria-controls="agents-more" onSelectedChange={onMore}>
          {moreLabel}
        </FilterChip>
      ) : (
        <AssistChip icon="filter_list" aria-expanded={moreOpen} aria-controls="agents-more" onClick={onMore}>
          {moreLabel}
        </AssistChip>
      )}
      {filtering && (
        <AssistChip icon="close" onClick={onClear}>
          Clear filters
        </AssistChip>
      )}
    </div>
  );
}

/** The agents tree: groups, parents and children, filters, keyboard arrows, new rows behind "N new". */
export function AgentsList({ selectedId, onStart }: { selectedId: string | null; onStart: () => void }) {
  const navigate = useNavigate();
  const { agent: agentRef } = useSearch({ from: "/agents" });
  const searchAgent = agentFromSearch(agentRef);
  const q = useSessions();
  const agents = useAgents();
  const online = useOnline();
  const tick = useNow();
  const slow = useDelayed(q.isLoading);

  const [filters, setFilters] = useState<ListFilters>({ ...NO_FILTERS, agent: searchAgent });
  const [moreOpen, setMoreOpen] = useState(false);
  const [overflow, setOverflow] = useState<StateFilter[]>([]);
  const [opened, setOpened] = useState<ReadonlyMap<string, boolean>>(() => new Map());
  const [collapsedGroups, setCollapsedGroups] = useState<ReadonlySet<GroupId>>(() => new Set());
  const [activeKey, setActiveKey] = useState<string | null>(null);

  const wrapRef = useRef<HTMLDivElement>(null);
  const rowsRef = useRef<HTMLDivElement>(null);
  const pendingFocus = useRef<string | null>(null);
  const lastRows = useRef<Row[]>([]);
  const focusedKey = useRef<string | null>(null);

  useEffect(() => {
    setFilters((f) => (f.agent === searchAgent ? f : { ...f, agent: searchAgent }));
  }, [searchAgent]);

  const inUse = useInUse(wrapRef, rowsRef);
  const past = usePastSessions(filters.archived);
  const pastRoots = useMemo(() => past.data?.pages.flatMap((p) => p.sessions), [past.data]);
  const all = useMemo(() => (q.data ? mergePast(q.data, pastRoots ?? []) : undefined), [q.data, pastRoots]);
  const filtered = useMemo(() => applyFilters(all ?? [], filters), [all, filters]);
  const byId = useMemo(() => new Map(filtered.map((s) => [s.id, s])), [filtered]);
  const expiryAfter = useCallback((at: number) => nextExpiry(filtered, at), [filtered]);
  const now = useNowReaching(tick, expiryAfter);
  const live = useMemo(() => layoutOf(filtered, now), [filtered, now]);
  const { layout, waiting, release } = useFrozenLayout(live, inUse);
  const askForRows = useReleaseOnArrival(past.data, release);
  const expansion: Expansion = useMemo(() => ({ sessions: opened, collapsedGroups }), [opened, collapsedGroups]);
  const rows = useMemo(() => flatten(layout, byId, expansion), [layout, byId, expansion]);
  const counts = useMemo(() => new Map(layout.groups.map((g) => [g.group as string, g.roots.filter((r) => byId.has(r.id)).length])), [layout, byId]);

  const selectedKey = selectedId ? `s:${selectedId}` : null;
  const resolvedActive = rows.some((r) => r.key === activeKey) ? activeKey : rows.some((r) => r.key === selectedKey) ? selectedKey : (rows[0]?.key ?? null);

  const virtual = rows.length > VIRTUAL_ABOVE;
  // The virtualizer returns functions that change; nothing here is memoized on them.
  // eslint-disable-next-line react-hooks/incompatible-library
  const virt = useVirtualizer({
    count: virtual ? rows.length : 0,
    getScrollElement: () => rowsRef.current,
    estimateSize: () => ROW_ESTIMATE,
    overscan: 10,
    getItemKey: (i) => rows[i]?.key ?? i,
  });

  const toggle = (row: Row) => {
    if (row.kind === "group") {
      const g = row.id as GroupId;
      setCollapsedGroups((c) => {
        const n = new Set(c);
        if (n.has(g)) n.delete(g);
        else n.add(g);
        return n;
      });
    } else {
      setOpened((m) => new Map(m).set(row.id, !row.expanded));
    }
  };
  const open = (id: string) => void navigate({ to: "/agents/$sessionId", params: { sessionId: id }, search: (prev) => (prev.agent ? { agent: prev.agent } : {}) });
  const setAgent = (agent: string) => {
    const ns = (agents.data ?? []).find((a) => a.name === agent)?.namespace;
    void navigate({ to: ".", search: (prev) => ({ ...prev, agent: agent ? (ns ? `${ns}/${agent}` : agent) : undefined }), replace: true });
  };
  const clearFilters = () => {
    setFilters(NO_FILTERS);
    setAgent("");
  };
  const focusKey = (key: string | undefined) => {
    if (!key) return;
    pendingFocus.current = key;
    setActiveKey(key);
  };

  // Move DOM focus to the wanted row once it exists (virtual rows may need a scroll first). After a row
  // disappears while it had focus, focus goes to its neighbour and is not lost to the page.
  useEffect(() => {
    const key = pendingFocus.current;
    if (key) {
      const el = rowsRef.current?.querySelector<HTMLElement>(`[data-row-key="${CSS.escape(key)}"]`);
      if (el) {
        el.focus();
        pendingFocus.current = null;
      } else if (virtual) {
        const i = rows.findIndex((r) => r.key === key);
        if (i >= 0) virt.scrollToIndex(i);
      }
    } else if (focusedKey.current && !rows.some((r) => r.key === focusedKey.current) && document.activeElement === document.body) {
      const was = lastRows.current.findIndex((r) => r.key === focusedKey.current);
      const next = rows[Math.min(Math.max(was, 0), rows.length - 1)];
      focusedKey.current = null;
      if (next) focusKey(next.key);
    }
    lastRows.current = rows;
  });

  const onKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    const el = (e.target as HTMLElement).closest<HTMLElement>("[data-row-key]");
    if (!el) return;
    const i = rows.findIndex((r) => r.key === el.dataset.rowKey);
    const row = rows[i];
    if (!row) return;
    const go = (to: number) => {
      e.preventDefault();
      focusKey(rows[Math.min(Math.max(to, 0), rows.length - 1)]?.key);
    };
    switch (e.key) {
      case "ArrowDown":
        return go(i + 1);
      case "ArrowUp":
        return go(i - 1);
      case "Home":
        return go(0);
      case "End":
        return go(rows.length - 1);
      case "ArrowRight":
        e.preventDefault();
        if (row.hasChildren && !row.expanded) toggle(row);
        else if (row.hasChildren) go(i + 1);
        return;
      case "ArrowLeft":
        e.preventDefault();
        if (row.hasChildren && row.expanded) toggle(row);
        else if (row.parentKey) focusKey(row.parentKey);
        return;
      case "Enter":
      case " ":
        e.preventDefault();
        if (row.kind === "group") toggle(row);
        else open(row.id);
        return;
    }
  };

  const setState = (id: StateFilter, on: boolean) =>
    setFilters((f) => ({ ...f, states: on ? [...f.states, id] : f.states.filter((x) => x !== id) }));

  const agentOptions = [{ value: "", label: "All agents" }, ...(agents.data ?? []).map((a) => ({ value: a.name, label: a.name }))];

  const renderRow = (row: Row) => (
    <RowView
      key={row.key}
      row={row}
      session={row.kind === "session" ? byId.get(row.id) : undefined}
      count={counts.get(row.id) ?? 0}
      selected={row.key === selectedKey}
      active={row.key === resolvedActive}
      now={now}
      unknown={!online}
      onToggle={toggle}
      onOpen={open}
    />
  );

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
    body = (
      <StateMessage title="No agents yet" action={{ label: "Start an agent", onClick: onStart, filled: true }}>
        Agents you start, and the ones that webhooks and schedules start, show up here.
      </StateMessage>
    );
  } else if (rows.length === 0) {
    body = (
      <StateMessage title="No agent matches" action={{ label: "Clear the filters", onClick: clearFilters }}>
        Nothing fits the search and the filters you set.
      </StateMessage>
    );
  } else {
    body = (
      <div
        role="tree"
        aria-label="Agents"
        className="agent-tree"
        onKeyDown={onKeyDown}
        onFocus={(e) => {
          focusedKey.current = (e.target as HTMLElement).closest<HTMLElement>("[data-row-key]")?.dataset.rowKey ?? null;
        }}
        style={virtual ? { height: virt.getTotalSize() } : undefined}
        data-virtual={virtual ? "" : undefined}
      >
        {virtual
          ? virt.getVirtualItems().map((v) => {
              const row = rows[v.index];
              if (!row) return null;
              return (
                <div key={v.key} data-index={v.index} ref={virt.measureElement} className="agent-tree__virtual" style={{ transform: `translateY(${v.start}px)` }}>
                  {renderRow(row)}
                </div>
              );
            })
          : rows.map(renderRow)}
      </div>
    );
  }

  return (
    <div className="agents-pane" ref={wrapRef}>
      <div className="agents-filters">
        <SearchField label="Search agents" value={filters.search} onChange={(search) => setFilters((f) => ({ ...f, search }))} />
        <StateChips
          filters={filters}
          moreOpen={moreOpen}
          onMore={() => setMoreOpen((o) => !o)}
          onState={setState}
          onClear={clearFilters}
          onOverflow={setOverflow}
        />
        <FilterChipSet label="Archived">
          <FilterChip selected={filters.archived} onSelectedChange={(archived) => {
              askForRows();
              setFilters((f) => ({ ...f, archived }));
            }}>
            Show archived
          </FilterChip>
        </FilterChipSet>
        {moreOpen && (
          <div className="agents-more" id="agents-more">
            {overflow.length > 0 && (
              <FilterChipSet label="Show only, more">
                {STATE_FILTERS.filter((f) => overflow.includes(f.id)).map((f) => (
                  <FilterChip key={f.id} selected={filters.states.includes(f.id)} onSelectedChange={(on) => setState(f.id, on)}>
                    {f.label}
                  </FilterChip>
                ))}
              </FilterChipSet>
            )}
            <Select label="Agent" value={filters.agent} onChange={setAgent} options={agentOptions} />
            <Select label="Started by" value={filters.startedBy} onChange={(startedBy) => setFilters((f) => ({ ...f, startedBy }))} options={STARTED_BY} />
          </div>
        )}
      </div>
      <div className="agents-rows" ref={rowsRef}>
        {waiting.length > 0 && (
          <div className="agents-new">
            <Button
              variant="tonal"
              onClick={() => {
                focusKey(`s:${waiting[0]}`);
                release();
              }}
            >
              {waiting.length} new
            </Button>
          </div>
        )}
        {body}
        {past.hasNextPage && !collapsedGroups.has("past") && (
          <div className="agents-older">
            <Button variant="tonal" disabled={past.isFetchingNextPage} onClick={() => {
                askForRows();
                void past.fetchNextPage();
              }}>
              Show older
            </Button>
          </div>
        )}
      </div>
    </div>
  );
}
