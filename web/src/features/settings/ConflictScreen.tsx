import { stringify } from "yaml";
import { useEffect, useMemo, useRef, useState } from "react";
import type { ConfigObject } from "@/api";
import { Button, RadioGroup } from "@/ui";
import { DiffBlock } from "./DiffBlock";
import { changedLine } from "./kinds";
import { threeWay } from "./model/merge";
import type { Choice } from "./model/merge";
import { pathText } from "./model/path";

const show = (v: unknown): string => (v === undefined ? "(not set)" : typeof v === "object" ? stringify(v, { lineWidth: 0 }).trim() : String(v));

export interface ConflictScreenProps {
  kind: string;
  name: string;
  base: string;
  mine: string;
  theirs: ConfigObject;
  onUseTheirs: () => void;
  onKeepMine: (merged: string) => void;
  onBack: () => void;
}

/** Both versions, field by field. "Use theirs" drops my edits; "Keep mine on top" lays them over the stored version. */
export function ConflictScreen({ kind, name, base, mine, theirs, onUseTheirs, onKeepMine, onBack }: ConflictScreenProps) {
  const merge = useMemo(() => threeWay(base, mine, theirs.yaml), [base, mine, theirs.yaml]);
  const [choices, setChoices] = useState<Record<string, Choice>>({});
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => heading.current?.focus(), []);
  const path = `${kind}/${name}.yaml`;
  return (
    <div className="object-review conflict">
      <h2 ref={heading} tabIndex={-1} className="type-title-large object-review__title">
        {changedLine(theirs.changedBy)}
      </h2>
      <p className="type-body-medium">
        {merge.conflicts.length === 0
          ? "Your changes and theirs touch different fields, so both can stay."
          : `Both of you changed ${merge.conflicts.length === 1 ? "one field" : `${merge.conflicts.length} fields`}. Pick a side for each.`}
      </p>
      {merge.conflicts.length > 0 && (
        <section aria-label="Conflicts" className="conflict__list">
          {merge.conflicts.map((c) => {
            const k = pathText(c.path);
            const chosen = choices[k] ?? "mine";
            return (
              <fieldset key={k} className="conflict__item">
                <legend className="type-title-small">
                  <code>{k}</code>
                </legend>
                <dl className="conflict__values">
                  <dt>Before</dt>
                  <dd>{show(c.base)}</dd>
                  <dt>Yours</dt>
                  <dd>{show(c.mine)}</dd>
                  <dt>Theirs</dt>
                  <dd>{show(c.theirs)}</dd>
                </dl>
                <RadioGroup
                  label={`Which value for ${k}`}
                  value={chosen}
                  onChange={(v) => setChoices({ ...choices, [k]: v as Choice })}
                  options={[
                    { value: "mine", label: "Keep mine" },
                    { value: "theirs", label: "Use theirs" },
                  ]}
                />
              </fieldset>
            );
          })}
        </section>
      )}
      <section aria-label="Their version" className="conflict__diff">
        <h3 className="type-title-small">What they changed</h3>
        <DiffBlock path={path} before={base} after={theirs.yaml} label="Their changes" />
      </section>
      <section aria-label="Your version" className="conflict__diff">
        <h3 className="type-title-small">What you changed</h3>
        <DiffBlock path={path} before={base} after={mine} label="Your changes" />
      </section>
      <div className="object-review__actions">
        <Button variant="text" onClick={onBack}>
          Back to editing
        </Button>
        <Button variant="outlined" onClick={onUseTheirs}>
          Use theirs
        </Button>
        <Button variant="filled" onClick={() => onKeepMine(merge.apply(choices))}>
          Keep mine on top
        </Button>
      </div>
    </div>
  );
}
