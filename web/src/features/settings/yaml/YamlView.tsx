import { lazy, Suspense, useMemo } from "react";
import { Progress } from "@/ui";
import type { Problem } from "../model/validate";
import type { ParseProblem } from "../model/doc";
import type { EditorProblem } from "./YamlEditor";

const YamlEditor = lazy(() => import("./YamlEditor"));

export interface YamlViewProps {
  text: string;
  onChange: (text: string) => void;
  onUndo: () => void;
  onRedo: () => void;
  readOnly: boolean;
  label: string;
  syntax: ParseProblem[];
  problems: Problem[];
  goTo: { offset: number; id: number } | null;
  /** a problem in the list was activated */
  onGoTo: (offset: number) => void;
}

/** The YAML tab: the editor, then a list of problems that works without the gutter. */
export function YamlView({ text, onChange, onUndo, onRedo, readOnly, label, syntax, problems, goTo, onGoTo }: YamlViewProps) {
  const marks = useMemo<EditorProblem[]>(
    () => [
      ...syntax.map((s) => ({ from: s.from, to: s.to, message: s.message, severity: "error" as const })),
      ...problems.map((p) => ({ from: p.from, to: p.to, message: p.message, severity: "error" as const })),
    ],
    [syntax, problems],
  );
  const list = [
    ...syntax.map((s) => ({ key: `s${s.from}`, line: s.line, text: s.message, offset: s.from })),
    ...problems.map((p) => ({ key: `p${p.path.join(".")}${p.message}`, line: p.line, text: p.message, offset: p.from })),
  ];
  return (
    <div className="yamlview">
      <Suspense fallback={<Progress label="Loading the YAML editor" />}>
        <YamlEditor value={text} onChange={onChange} onUndo={onUndo} onRedo={onRedo} readOnly={readOnly} label={label} problems={marks} goTo={goTo} />
      </Suspense>
      <p className="yamlview__hint type-body-small">Press Escape, then Tab, to leave the editor. Undo and redo cover the form too.</p>
      {list.length > 0 && (
        <section className="problems-box" aria-label="Problems">
          <h3 className="type-title-small">
            {list.length} {list.length === 1 ? "problem" : "problems"}
          </h3>
          <ul className="problems">
            {list.map((p) => (
              <li key={p.key}>
                <button type="button" className="problems__go" onClick={() => onGoTo(p.offset)}>
                  Line {p.line}: {p.text}
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}
