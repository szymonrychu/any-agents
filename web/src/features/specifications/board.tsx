import { useState } from "react";
import { useSpecBoard, useSpecs } from "@/api";
import type { SpecBoardCard } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Anchor } from "@/features/rag/Related";
import { Isolate, Progress, Select } from "@/ui";
import { STATUS_LABEL } from "./spec";
import "./specifications.css";

const ALL = "";

export const specHref = (name: string) => `/specifications/${encodeURIComponent(name)}`;

function Card({ spec }: { spec: SpecBoardCard }) {
  return (
    <li className="spc-card" data-testid="spec-card">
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
    </li>
  );
}

export function BoardPage() {
  const [label, setLabel] = useState(ALL);
  const labels = [...new Set((useSpecs().data ?? []).flatMap((s) => s.labels))].sort();
  const board = useSpecBoard(label);
  return (
    <div className="spc-page">
      <div className="spc-filters">
        <Select label="Label" value={label} onChange={setLabel} options={[{ value: ALL, label: "All labels" }, ...labels.map((l) => ({ value: l, label: l }))]} />
      </div>
      <QueryGate query={board} what="The board did not load">
        {(columns) => (
          <div className="spc-board">
            {columns.map((c) => (
              <section key={c.status} aria-label={STATUS_LABEL[c.status]} className="spc-column">
                <h2 className="type-title-small">{`${STATUS_LABEL[c.status]} ${c.specs.length}`}</h2>
                <ul className="spc-cards">
                  {c.specs.map((s) => (
                    <Card key={s.name} spec={s} />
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
