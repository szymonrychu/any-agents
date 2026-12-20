import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useSpecBoard, useSpecs, useUpdateSpec } from "@/api";
import type { SpecBoardCard, SpecStatus } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Anchor } from "@/features/rag/Related";
import { Button, IconButton, Isolate, Menu, MenuItem, Progress, Select, useSnackbar } from "@/ui";
import { STATUS_LABEL } from "./spec";
import { SpecFormDialog } from "./specform";
import "./specifications.css";

const ALL = "";

export const specHref = (name: string) => `/specifications/${encodeURIComponent(name)}`;

function MoveMenu({ spec, onMove }: { spec: SpecBoardCard; onMove: (status: SpecStatus) => void }) {
  if (spec.actions.length === 0) return null;
  return (
    <Menu trigger={<IconButton icon="more_vert" label={`Move ${spec.name} to`} />}>
      {spec.actions.map((a) => (
        <MenuItem key={a.status} onSelect={() => onMove(a.status)}>
          {a.label}
        </MenuItem>
      ))}
    </Menu>
  );
}

function Card({ spec, onMove }: { spec: SpecBoardCard; onMove: (status: SpecStatus) => void }) {
  return (
    <li
      className="spc-card"
      data-testid="spec-card"
      draggable
      onDragStart={(e) => {
        e.dataTransfer.setData("text/plain", spec.name);
        e.dataTransfer.effectAllowed = "move";
      }}
    >
      <div className="spc-card__head">
        <h3 className="type-title-small spc-card__title">
          <Anchor to={specHref(spec.name)}>
            <Isolate>{spec.name}</Isolate>
          </Anchor>
        </h3>
        <MoveMenu spec={spec} onMove={onMove} />
      </div>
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
    </li>
  );
}

export function BoardPage() {
  const [label, setLabel] = useState(ALL);
  const labels = [...new Set((useSpecs().data ?? []).flatMap((s) => s.labels))].sort();
  const board = useSpecBoard(label);
  const navigate = useNavigate();
  const snackbar = useSnackbar();
  const update = useUpdateSpec();
  const [creating, setCreating] = useState(false);
  const move = (spec: SpecBoardCard, status: SpecStatus) =>
    update.mutate({ name: spec.name, patch: { status } }, { onError: (e) => snackbar.show({ message: e.message }) });
  const drop = (status: SpecStatus, name: string) => {
    const spec = board.data?.flatMap((c) => c.specs).find((s) => s.name === name);
    if (!spec || spec.status === status) return;
    if (status === "approved" && spec.status === "review") void navigate({ href: `${specHref(name)}/approvals` });
    else if (spec.moves.includes(status)) move(spec, status);
    else snackbar.show({ message: `${name} cannot move from ${STATUS_LABEL[spec.status]} to ${STATUS_LABEL[status]}.` });
  };
  return (
    <div className="spc-page">
      <div className="spc-filters spc-filters--row">
        <Button variant="tonal" icon="add" onClick={() => setCreating(true)}>
          New specification
        </Button>
        <SpecFormDialog open={creating} onClose={() => setCreating(false)} />
        <Select label="Label" value={label} onChange={setLabel} options={[{ value: ALL, label: "All labels" }, ...labels.map((l) => ({ value: l, label: l }))]} />
      </div>
      <QueryGate query={board} what="The board did not load">
        {(columns) => (
          <div className="spc-board">
            {columns.map((c) => (
              <section
                key={c.status}
                aria-label={STATUS_LABEL[c.status]}
                className="spc-column"
                onDragOver={(e) => e.preventDefault()}
                onDrop={(e) => {
                  e.preventDefault();
                  drop(c.status, e.dataTransfer.getData("text/plain"));
                }}
              >
                <h2 className="type-title-small">{`${STATUS_LABEL[c.status]} ${c.specs.length}`}</h2>
                <ul className="spc-cards">
                  {c.specs.map((s) => (
                    <Card key={s.name} spec={s} onMove={(status) => move(s, status)} />
                  ))}
                </ul>
              </section>
            ))}
          </div>
        )}
      </QueryGate>
    </div>
  );
}
