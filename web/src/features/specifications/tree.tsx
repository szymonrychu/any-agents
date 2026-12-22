import { useEffect, useMemo, useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import { useSpecGraphStyle } from "@/api";
import type { SpecDecision } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Button, Graph, Isolate } from "@/ui";
import type { GraphEdge, GraphNode } from "@/ui";
import { Decide, answerLine } from "./decide";
import { ancestors, buildTree, flatten, hangsOn, parentOptionLabel, unlocksWhen } from "./decisiontree";
import type { DecisionNode } from "./decisiontree";
import "./specifications.css";

const hasAnswer = (d: SpecDecision) => d.chosen >= 0 || d.answer !== "";

function Title({ d, id }: { d: SpecDecision; id?: string }) {
  return (
    <p id={id} className="type-title-small">
      {`Decision ${d.id}: `}
      <Isolate>{d.question}</Isolate>
    </p>
  );
}

function Body({ d, list, editable, onAnswered }: { d: SpecDecision; list: SpecDecision[]; editable: boolean; onAnswered?: () => void }) {
  const key = `${d.chosen}|${d.answer}`;
  const [repick, setRepick] = useState("");
  if (d.state === "locked")
    return (
      <>
        <p className="type-body-medium">
          <span className="spc-badge">Locked</span> {unlocksWhen(d, list)}
        </p>
        {hasAnswer(d) && <p className="type-body-medium">{`Dormant answer: ${answerLine(d)}`}</p>}
      </>
    );
  if (d.state === "open") return <Decide decision={d} onAnswered={onAnswered} />;
  return (
    <>
      <p className="type-body-medium spc-muted">{answerLine(d)}</p>
      {d.state === "decided" && editable && (
        <div className="spc-actions">
          <Button variant="text" onClick={() => setRepick(repick === key ? "" : key)}>
            {repick === key ? "Keep answer" : "Change answer"}
          </Button>
        </div>
      )}
      {repick === key && <Decide decision={d} />}
    </>
  );
}

interface TreeProps {
  list: SpecDecision[];
  /** The spec still accepts a changed answer (draft or review). */
  editable: boolean;
  /** A decision to land on, for example from the step screen. */
  focusId?: number;
}

/** Decisions as a WAI-ARIA tree: follow-ups sit under the option of their parent that unlocks them. */
export function DecisionTree({ list, editable, focusId }: TreeProps) {
  const roots = useMemo(() => buildTree(list), [list]);
  const [folded, setFolded] = useState<ReadonlySet<number>>(new Set());
  const [cur, setCur] = useState(focusId ?? roots[0]?.d.id ?? 0);
  const root = useRef<HTMLUListElement>(null);
  const focusItem = (id: number) => root.current?.querySelector<HTMLElement>(`[data-did="${id}"]`)?.focus();
  useEffect(() => {
    if (focusId) focusItem(focusId);
  }, [focusId]);
  const visible = (nodes: DecisionNode[]): DecisionNode[] => nodes.flatMap((n) => [n, ...(folded.has(n.d.id) ? [] : visible(n.children))]);
  const toggle = (id: number, fold: boolean) =>
    setFolded((f) => {
      const next = new Set(f);
      if (fold) next.add(id);
      else next.delete(id);
      return next;
    });
  const onKeyDown = (e: KeyboardEvent<HTMLUListElement>) => {
    const li = (e.target as HTMLElement).closest<HTMLElement>('[role="treeitem"]');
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
    } else if ((key === "Enter" || key === " ") && node.children.length > 0) toggle(node.d.id, open);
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
        aria-labelledby={`spc-dt-${d.id}`}
        data-did={d.id}
        tabIndex={cur === d.id ? 0 : -1}
        className={d.state === "locked" ? "spc-tnode spc-tnode--locked" : "spc-tnode"}
      >
        <div className="spc-decision">
          <Title d={d} id={`spc-dt-${d.id}`} />
          {d.parent > 0 && <p className="type-body-small spc-muted">{hangsOn(d, list)}</p>}
          <Body d={d} list={list} editable={editable} />
          {kids && (
            <div className="spc-actions">
              <Button variant="text" onClick={() => toggle(d.id, open)}>
                {`${open ? "Collapse" : "Show"} follow-ups of decision ${d.id}`}
              </Button>
            </div>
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
  return (
    <ul ref={root} role="tree" aria-label="Decision tree" className="spc-ttree" onKeyDown={onKeyDown} onFocus={(e) => {
      const id = Number((e.target as HTMLElement).closest<HTMLElement>('[role="treeitem"]')?.dataset.did);
      if (id) setCur(id);
    }}>
      {roots.map((n) => item(n, 1))}
    </ul>
  );
}

/** One open question per screen, for a phone. */
export function DecisionWizard({ list, onTree }: { list: SpecDecision[]; onTree: (focus?: number) => void }) {
  const all = useMemo(() => flatten(buildTree(list)), [list]);
  const open = all.filter((d) => d.state === "open");
  const [at, setAt] = useState(0);
  const [after, setAfter] = useState(0);
  const answered = all.find((d) => d.id === after);
  let current: SpecDecision | undefined = open.find((d) => d.id === at) ?? open[0];
  if (answered && answered.state !== "open") {
    const later = open.filter((d) => all.indexOf(d) > all.indexOf(answered));
    current = open.find((d) => d.parent === after) ?? later[0] ?? open[0];
  }
  const go = (d: SpecDecision | undefined) => {
    setAfter(0);
    if (d) setAt(d.id);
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
          {current.parent > 0 && <p className="type-body-small spc-muted">{hangsOn(current, list)}</p>}
          <Decide decision={current} onAnswered={() => setAfter(current.id)} />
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
              <li key={d.id} className="spc-tnode--locked">
                <Title d={d} />
                <p className="type-body-medium">
                  <span className="spc-badge">Locked</span> {unlocksWhen(d, list)}
                </p>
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
  const nodes = list.map((d): GraphNode => ({ id: String(d.id), label: `${d.id}: ${d.question}`, slot: d.state === "open" ? "todo" : d.state === "decided" ? "done" : "archived", classes: d.state === "locked" ? ["external"] : [] }));
  const edges = list.filter((d) => d.parent > 0).map((d): GraphEdge => ({ id: `e${d.id}`, source: String(d.parent), target: String(d.id), label: parentOptionLabel(d, list) }));
  return (
    <QueryGate query={style} what="The graph style did not load">
      {(s) => <Graph nodes={nodes} edges={edges} style={s} rankDir="LR" label="Decision graph" onOpen={(id) => onOpen(Number(id))} />}
    </QueryGate>
  );
}
