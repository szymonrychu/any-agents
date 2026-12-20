import { useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import { useMoveSpec, useSpecBoard, useSpecs, useUpdateSpec } from "@/api";
import type { SpecBoardCard, SpecStatus } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Anchor } from "@/features/rag/Related";
import { Button, Isolate, Progress, Select, useFullscreen, useSnackbar } from "@/ui";
import { useCardDrag } from "./boarddrag";
import type { Over } from "./boarddrag";
import { useBoardZoom } from "./boardzoom";
import { STATUS_LABEL } from "./spec";
import "./specifications.css";

const ALL = "";

export const specHref = (name: string) => `/specifications/${encodeURIComponent(name)}`;

function CardBody({ spec }: { spec: SpecBoardCard }) {
  return (
    <>
      <h3 className="type-title-small spc-card__title">
        <Anchor to={specHref(spec.name)}>
          <Isolate>{spec.name}</Isolate>
        </Anchor>
      </h3>
      <p className="type-body-small spc-muted">
        <Isolate>{spec.title}</Isolate>
      </p>
      <Progress value={spec.progress.percent} label={`${spec.name} progress`} />
      <p className="type-label-small spc-muted">{`${spec.progress.done} of ${spec.progress.total} tasks done`}</p>
      {spec.labels.length > 0 && <p className="type-label-small">{spec.labels.join(", ")}</p>}
      {spec.blocked && <p className="type-label-small">Blocked</p>}
      {spec.status === "review" && (
        <Anchor to={`${specHref(spec.name)}/approvals`} label={`Review ${spec.name}`}>
          Review
        </Anchor>
      )}
    </>
  );
}

export function BoardPage() {
  const [label, setLabel] = useState(ALL);
  const labels = [...new Set((useSpecs().data ?? []).flatMap((s) => s.labels))].sort();
  const board = useSpecBoard(label);
  const navigate = useNavigate();
  const snackbar = useSnackbar();
  const update = useUpdateSpec();
  const reorder = useMoveSpec();
  const fullscreen = useFullscreen();
  const scroller = useRef<HTMLDivElement>(null);
  const refocus = useRef<{ name: string; lane: SpecStatus } | null>(null);
  const columns = board.data ?? [];
  const zoom = useBoardZoom(scroller, columns.length);
  const find = (name: string) => columns.flatMap((c) => c.specs).find((s) => s.name === name);
  const fail = (e: Error) => {
    refocus.current = null;
    snackbar.show({ message: e.message });
  };
  const move = (spec: SpecBoardCard, status: SpecStatus) => update.mutate({ name: spec.name, patch: { status } }, { onError: fail });
  const place = (name: string, relativeTo: string, position: "before" | "after") => {
    refocus.current = { name, lane: find(name)!.status };
    reorder.mutate({ name, relativeTo, position }, { onError: fail });
  };
  const drop = (status: SpecStatus, name: string) => {
    const spec = find(name);
    if (!spec || spec.status === status) return;
    if (status === "approved" && spec.status === "review") void navigate({ href: `${specHref(name)}/approvals` });
    else if (spec.moves.includes(status)) {
      refocus.current = { name, lane: status };
      move(spec, status);
    }
    else snackbar.show({ message: `${name} cannot move from ${STATUS_LABEL[spec.status]} to ${STATUS_LABEL[status]}.` });
  };
  const dropOn = (name: string, over: Over) => {
    const spec = find(name);
    if (!spec) return;
    if (over.status !== spec.status) return drop(over.status, name);
    const all = columns.find((c) => c.status === spec.status)?.specs ?? [];
    const rest = all.filter((s) => s.name !== name);
    const now = over.before === null ? rest.length : rest.findIndex((s) => s.name === over.before);
    if (now === all.indexOf(spec)) return;
    if (over.before !== null) place(name, over.before, "before");
    else place(name, rest[rest.length - 1]!.name, "after");
  };
  const { drag, press, wasDrag } = useCardDrag(scroller, dropOn);
  const dragged = drag ? find(drag.name) : undefined;

  const key = (spec: SpecBoardCard, e: KeyboardEvent) => {
    if (!e.altKey || e.target !== e.currentTarget) return;
    const lane = columns.find((c) => c.status === spec.status)!;
    const at = lane.specs.findIndex((s) => s.name === spec.name);
    const lanes = columns.map((c) => c.status);
    const step = e.key === "ArrowLeft" ? -1 : e.key === "ArrowRight" ? 1 : 0;
    if (step) {
      const order = step < 0 ? lanes.slice(0, lanes.indexOf(spec.status)).reverse() : lanes.slice(lanes.indexOf(spec.status) + 1);
      const target = order.find((s) => spec.moves.includes(s));
      if (target) drop(target, spec.name);
    } else if (e.key === "ArrowUp" && at > 0) place(spec.name, lane.specs[at - 1]!.name, "before");
    else if (e.key === "ArrowDown" && at < lane.specs.length - 1) place(spec.name, lane.specs[at + 1]!.name, "after");
    else return;
    e.preventDefault();
  };

  useEffect(() => {
    const want = refocus.current;
    const el = want && scroller.current?.querySelector<HTMLElement>(`[data-lane="${want.lane}"] [data-spec="${CSS.escape(want.name)}"]`);
    if (el) {
      el.focus();
      refocus.current = null;
    }
  });

  return (
    <div className={`spc-page ${fullscreen.className}`} onKeyDown={fullscreen.onKeyDown}>
      <div className="spc-toolbar">
        <Select label="Label" value={label} onChange={setLabel} options={[{ value: ALL, label: "All labels" }, ...labels.map((l) => ({ value: l, label: l }))]} />
        <div className="spc-zoom" role="group" aria-label="Zoom">
          <Button variant="outlined" aria-label="Zoom out" disabled={zoom.level <= zoom.min} onClick={zoom.zoomOut}>
            -
          </Button>
          <span className="type-label-large" aria-live="polite">{`${Math.round(zoom.level * 100)}%`}</span>
          <Button variant="outlined" aria-label="Zoom in" disabled={zoom.level >= 1} onClick={zoom.zoomIn}>
            +
          </Button>
        </div>
        {fullscreen.button}
      </div>
      <div ref={scroller} className={drag ? "spc-board spc-board--drag" : "spc-board"}>
        <QueryGate query={board} what="The board did not load">
          {(cols) => (
            <div className="spc-lanes" style={{ zoom: zoom.level }}>
              {cols.map((c) => (
                <section
                  key={c.status}
                  aria-label={STATUS_LABEL[c.status]}
                  data-lane={c.status}
                  className={drag?.over?.status === c.status && dragged?.status !== c.status ? "spc-column spc-column--over" : "spc-column"}
                >
                  <h2 className="type-title-small">{`${STATUS_LABEL[c.status]} ${c.specs.length}`}</h2>
                  <ul className={drag?.over?.status === c.status && dragged?.status === c.status && drag.over.before === null ? "spc-cards spc-cards--end" : "spc-cards"}>
                    {c.specs.map((s) => (
                      <li
                        key={s.name}
                        className={`spc-card${drag?.name === s.name ? " spc-card--lifted" : ""}${drag?.over?.before === s.name && dragged?.status === c.status && drag.over.status === c.status ? " spc-card--before" : ""}`}
                        data-testid="spec-card"
                        data-spec={s.name}
                        tabIndex={0}
                        onPointerDown={(e) => press(e, s.name)}
                        onKeyDown={(e) => key(s, e)}
                        onDragStart={(e) => e.preventDefault()}
                        onContextMenu={(e) => e.preventDefault()}
                        onClickCapture={(e) => {
                          if (wasDrag()) {
                            e.preventDefault();
                            e.stopPropagation();
                          }
                        }}
                      >
                        <CardBody spec={s} />
                      </li>
                    ))}
                  </ul>
                </section>
              ))}
            </div>
          )}
        </QueryGate>
      </div>
      {drag && dragged && (
        <div className="spc-card spc-ghost" aria-hidden="true" style={{ left: drag.x - drag.dx, top: drag.y - drag.dy, width: drag.w / zoom.level, transform: `scale(${zoom.level})` }}>
          <CardBody spec={dragged} />
        </div>
      )}
    </div>
  );
}
