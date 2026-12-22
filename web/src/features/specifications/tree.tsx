import { useEffect, useMemo, useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import { hasAnswer, useSpecGraphStyle } from "@/api";
import type { SpecDecision } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Button, Graph, Isolate } from "@/ui";
import { Decide, answerLine } from "./decide";
import { ancestors, buildTree, flatten, graphOf, hangsOn, unlocksWhen } from "./decisiontree";
import type { DecisionNode } from "./decisiontree";
import "./specifications.css";

const STATE_LABEL = { open: "Open", decided: "Answered", locked: "Locked", retired: "Retired" } as const;

export function Title({ d, id }: { d: SpecDecision; id?: string }) {
  return (
    <p id={id} className="type-title-small">
      {`Decision ${d.id}: `}
      <Isolate>{d.question}</Isolate>
    </p>
  );
}

/** Where a follow-up hangs: "Follow-up of decision N: option"; nothing for a root. */
function FollowUpOf({ d, list }: { d: SpecDecision; list: SpecDecision[] }) {
  return d.parent > 0 ? <p className="type-body-small spc-muted">{hangsOn(d, list)}</p> : null;
}

/** What a tree card says about a decision; it holds no controls. */
export function Summary({ d, list }: { d: SpecDecision; list: SpecDecision[] }) {
  return (
    <>
      <FollowUpOf d={d} list={list} />
      <p className="type-body-medium">
        <span className="spc-badge">{STATE_LABEL[d.state]}</span>
        {d.state === "locked" && ` ${unlocksWhen(d, list)}`}
        {d.state === "decided" && ` ${answerLine(d)}`}
      </p>
      {d.state === "locked" && hasAnswer(d) && <p className="type-body-medium">{`Dormant answer: ${answerLine(d)}`}</p>}
      {d.state === "retired" && <p className="type-body-medium spc-muted">{answerLine(d)}</p>}
    </>
  );
}

/** Whether the selected decision gets a panel: open ones, and decided ones while answers can change. */
const hasPanel = (d: SpecDecision, editable: boolean) => d.state === "open" || (d.state === "decided" && editable);

/** The controls of the selected decision, outside the tree so the tree stays one tab stop. */
function Panel({ d, editable, id }: { d: SpecDecision; editable: boolean; id: string }) {
  const key = `${d.chosen}|${d.answer}`;
  const [repick, setRepick] = useState("");
  if (!hasPanel(d, editable)) return null;
  return (
    <section id={id} aria-label={`Answer decision ${d.id}`} className="spc-tpanel">
      <Title d={d} />
      {(d.state === "open" || repick === key) && <Decide decision={d} />}
      {d.state === "decided" && (
        <div className="spc-actions">
          <Button variant="text" onClick={() => setRepick(repick === key ? "" : key)}>
            {repick === key ? "Keep answer" : "Change answer"}
          </Button>
        </div>
      )}
    </section>
  );
}

/** The decision a link to #decision-<id> names, when the list holds it. */
export function hashDecision(list: SpecDecision[]): number {
  const id = Number(/^#decision-(\d+)$/.exec(window.location.hash)?.[1]);
  return list.some((d) => d.id === id) ? id : 0;
}

/** The hash is spent once the tree has landed on it, so a later mount keeps the user's pick. */
export function spendHash() {
  if (/^#decision-\d+$/.test(window.location.hash)) window.history.replaceState(window.history.state, "", window.location.pathname + window.location.search);
}

interface TreeProps {
  list: SpecDecision[];
  /** The spec still accepts a changed answer (draft or review). */
  editable: boolean;
  /** A decision to land on, for example from the step screen. */
  focusId?: number;
}

/** Decisions as a WAI-ARIA tree of read-only cards: follow-ups sit under the option of their parent that unlocks them. Enter or a click selects one; its controls show beside or below the tree. */
export function DecisionTree({ list, editable, focusId }: TreeProps) {
  const roots = useMemo(() => buildTree(list), [list]);
  const [folded, setFolded] = useState<ReadonlySet<number>>(new Set());
  const first = focusId ?? hashDecision(list);
  const [cur, setCur] = useState(first || (roots[0]?.d.id ?? 0));
  const [picked, setPicked] = useState(first);
  // a pick by the user brings its panel into view: below the wide breakpoint it sits under the whole tree
  const [reveals, setReveals] = useState(0);
  const pick = (id: number) => {
    // a pick by the user ends any link still waiting for its decision
    spendHash();
    setPicked(id);
    setReveals((n) => n + 1);
  };
  useEffect(() => {
    if (reveals > 0) document.getElementById("spc-dpanel")?.scrollIntoView?.({ block: "nearest" });
  }, [reveals]);
  const root = useRef<HTMLUListElement>(null);
  const [seen, setSeen] = useState<number>();
  if (focusId !== seen) {
    setSeen(focusId);
    if (focusId) {
      spendHash();
      setCur(focusId);
      setPicked(focusId);
    }
  }
  // landing on a decision (from the wizard or the graph) focuses it and brings it into view
  useEffect(() => {
    if (!focusId) return;
    const el = root.current?.querySelector<HTMLElement>(`[data-did="${focusId}"]`);
    el?.focus();
    el?.scrollIntoView?.({ block: "nearest" });
  }, [focusId]);
  // a link to #decision-<id> lands on that decision: its ancestors unfold, it is selected, and it takes focus once rendered
  const [landing, setLanding] = useState({ id: 0, n: 0 });
  useEffect(() => {
    const land = () => {
      const id = hashDecision(list);
      if (!id) return;
      const up = new Set<number>();
      for (let p = list.find((x) => x.id === id)?.parent; p && !up.has(p); p = list.find((x) => x.id === p)?.parent) up.add(p);
      setFolded((f) => ([...up].some((x) => f.has(x)) ? new Set([...f].filter((x) => !up.has(x))) : f));
      setCur(id);
      pick(id);
      setLanding((l) => ({ id, n: l.n + 1 }));
      spendHash();
    };
    window.addEventListener("hashchange", land);
    // a hash that names a decision the list did not hold yet lands once a refetch brings it
    if (!picked && hashDecision(list)) land();
    return () => window.removeEventListener("hashchange", land);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [list]);
  useEffect(() => {
    if (!landing.id) return;
    const el = root.current?.querySelector<HTMLElement>(`[data-did="${landing.id}"]`);
    el?.focus();
    el?.scrollIntoView?.({ block: "nearest" });
  }, [landing]);
  // the first render lands on the decision the hash names; the hash is spent then, so a later mount keeps the user's pick
  useEffect(() => {
    if (!focusId && picked) {
      const el = document.getElementById(`decision-${picked}`);
      el?.scrollIntoView?.({ block: "nearest" });
      el?.focus();
      spendHash();
    }
    // only the first render follows the hash; later picks scroll through reveals
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const sel = list.find((d) => d.id === picked) ?? list.find((d) => d.state === "open") ?? roots[0]?.d;
  const focusItem = (id: number) => root.current?.querySelector<HTMLElement>(`[data-did="${id}"]`)?.focus();
  const visible = (nodes: DecisionNode[]): DecisionNode[] => nodes.flatMap((n) => [n, ...(folded.has(n.d.id) ? [] : visible(n.children))]);
  const toggle = (id: number, fold: boolean) =>
    setFolded((f) => {
      const next = new Set(f);
      if (fold) next.add(id);
      else next.delete(id);
      return next;
    });
  const itemOf = (e: { target: EventTarget }) => (e.target as HTMLElement).closest<HTMLElement>('[role="treeitem"]');
  const onKeyDown = (e: KeyboardEvent<HTMLUListElement>) => {
    const li = itemOf(e);
    if (!li || li !== e.target) return;
    const flat = visible(roots);
    const at = flat.findIndex((n) => n.d.id === Number(li.dataset.did));
    const node = flat[at];
    if (!node) return;
    const open = node.children.length > 0 && !folded.has(node.d.id);
    const go = (n: DecisionNode | undefined) => n && focusItem(n.d.id);
    const key = e.key;
    if (key === "ArrowDown") go(flat[at + 1]);
    else if (key === "ArrowUp") go(flat[at - 1]);
    else if (key === "Home") go(flat[0]);
    else if (key === "End") go(flat[flat.length - 1]);
    else if (key === "ArrowRight") {
      if (node.children.length > 0 && !open) toggle(node.d.id, false);
      else go(node.children[0]);
    } else if (key === "ArrowLeft") {
      if (open) toggle(node.d.id, true);
      else go(flat.find((n) => n.children.some((c) => c.d.id === node.d.id)));
    } else if (key === "Enter") pick(node.d.id);
    else if (key === " " && node.children.length > 0) toggle(node.d.id, open);
    else return;
    e.preventDefault();
  };
  const item = (n: DecisionNode, level: number) => {
    const { d } = n;
    const kids = n.children.length > 0;
    const open = kids && !folded.has(d.id);
    return (
      <li
        key={d.id}
        role="treeitem"
        aria-level={level}
        aria-expanded={kids ? open : undefined}
        aria-selected={sel?.id === d.id}
        aria-controls={sel?.id === d.id && hasPanel(d, editable) ? "spc-dpanel" : undefined}
        aria-labelledby={`spc-dt-${d.id}`}
        id={`decision-${d.id}`}
        data-did={d.id}
        tabIndex={tabId === d.id ? 0 : -1}
        className={`spc-tnode${d.state === "locked" ? " spc-tnode--locked" : ""}${sel?.id === d.id ? " spc-tnode--picked" : ""}`}
      >
        <div className="spc-decision">
          <Title d={d} id={`spc-dt-${d.id}`} />
          <Summary d={d} list={list} />
          {kids && (
            <span aria-hidden="true" className="spc-twisty type-label-large" onClick={(e) => { e.stopPropagation(); toggle(d.id, open); }}>
              {open ? "Hide follow-ups" : "Show follow-ups"}
            </span>
          )}
        </div>
        {open && (
          <ul role="group" className="spc-tgroup" data-deep={level >= 4}>
            {n.children.map((c) => item(c, level + 1))}
          </ul>
        )}
      </li>
    );
  };
  // exactly one item is the tab stop, even when cur names an item that is gone or folded away
  const shown = visible(roots);
  const tabId = shown.some((n) => n.d.id === cur) ? cur : shown[0]?.d.id;
  if (roots.length === 0) return <p className="type-body-medium">No decisions yet.</p>;
  return (
    <div className="spc-dtree">
      <ul
        ref={root}
        role="tree"
        aria-label="Decision tree"
        className="spc-ttree"
        onKeyDown={onKeyDown}
        onFocus={(e) => {
          const id = Number(itemOf(e)?.dataset.did);
          if (id) setCur(id);
        }}
        onClick={(e) => {
          const id = Number(itemOf(e)?.dataset.did);
          if (id) pick(id);
        }}
      >
        {roots.map((n) => item(n, 1))}
      </ul>
      {sel && <Panel key={sel.id} d={sel} editable={editable} id="spc-dpanel" />}
    </div>
  );
}

/** One open question per screen, for a phone. */
export function DecisionWizard({ list, onTree }: { list: SpecDecision[]; onTree: (focus?: number) => void }) {
  const all = useMemo(() => flatten(buildTree(list)), [list]);
  const open = all.filter((d) => d.state === "open");
  const [shownId, setShownId] = useState(0);
  const [answeredId, setAnsweredId] = useState(0);
  const answered = all.find((d) => d.id === answeredId);
  let current: SpecDecision | undefined = open.find((d) => d.id === shownId) ?? open[0];
  if (answered && answered.state !== "open") {
    const later = open.filter((d) => all.indexOf(d) > all.indexOf(answered));
    current = open.find((d) => d.parent === answeredId) ?? later[0] ?? open[0];
  }
  const go = (d: SpecDecision | undefined) => {
    setAnsweredId(0);
    if (d) setShownId(d.id);
  };
  const idx = current ? open.indexOf(current) : -1;
  const locked = all.filter((d) => d.state === "locked");
  const crumbs = current ? ancestors(current, list) : [];
  return (
    <section aria-label="Step through the open decisions" className="spc-wizard">
      {crumbs.length > 0 && (
        <nav aria-label="Parent answers">
          <ol className="spc-crumbs type-body-medium spc-muted">
            {crumbs.map((c) => (
              <li key={c.id}>{`Decision ${c.id}: ${c.options[c.chosen] ?? c.answer}`}</li>
            ))}
          </ol>
        </nav>
      )}
      {current ? (
        <div className="spc-decision" key={current.id}>
          <p className="type-body-small spc-muted">{`Question ${idx + 1} of ${open.length}`}</p>
          <Title d={current} />
          <FollowUpOf d={current} list={list} />
          <Decide decision={current} onAnswered={() => setAnsweredId(current.id)} />
        </div>
      ) : (
        <p className="type-body-medium">No open questions.</p>
      )}
      <div className="spc-actions">
        <Button variant="outlined" onClick={() => go(open[idx - 1])} disabled={idx < 1}>
          Back
        </Button>
        <Button variant="outlined" onClick={() => go(open[idx + 1])} disabled={idx < 0 || idx >= open.length - 1}>
          Next
        </Button>
        <Button variant="text" onClick={() => go(open[(idx + 1) % open.length])} disabled={open.length < 2}>
          Skip
        </Button>
        <Button variant="tonal" onClick={() => onTree()}>
          Whole tree
        </Button>
      </div>
      {locked.length > 0 && (
        <section aria-label="Locked questions">
          <p className="type-title-small">Locked questions</p>
          <ul className="spc-rows">
            {locked.map((d) => (
              <li key={d.id} className="spc-decision--locked">
                <Title d={d} />
                <Summary d={d} list={list} />
                <Button variant="text" onClick={() => onTree(d.id)}>
                  {`Show decision ${d.id} in the whole tree`}
                </Button>
              </li>
            ))}
          </ul>
        </section>
      )}
    </section>
  );
}

/** Overview of the tree for a wide window: decisions as nodes, edges labelled with the option. */
export function DecisionGraph({ list, onOpen }: { list: SpecDecision[]; onOpen: (id: number) => void }) {
  const style = useSpecGraphStyle();
  const { nodes, edges } = graphOf(list);
  return (
    <QueryGate query={style} what="The graph style did not load">
      {(s) => <Graph nodes={nodes} edges={edges} style={s} rankDir="LR" label="Decision graph" onOpen={(id) => onOpen(Number(id))} />}
    </QueryGate>
  );
}
