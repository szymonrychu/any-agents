import { useEffect, useMemo, useRef, useState } from "react";
import { isApiError, useCreateConfigObject, useSaveConfigObject } from "@/api";
import type { ConfigObject, FieldError } from "@/api";
import { Banner, Button, Progress, Isolate } from "@/ui";
import { DiffBlock } from "./DiffBlock";
import { changeLabel, changesBetween } from "./model/changes";
import { pathText } from "./model/path";
import { NOTE } from "./parts";

export interface ReviewScreenProps {
  kind: string;
  namespace: string;
  name: string;
  /** a new object: saving creates it */
  create: boolean;
  base: string;
  baseRv: string;
  text: string;
  managedSource: string;
  onBack: () => void;
  onFieldErrors: (errors: FieldError[]) => void;
  onGoToField: (path: string) => void;
  onConflict: (current: ConfigObject) => void;
  onSaved: (object: ConfigObject) => void;
}

type Phase = { name: "checking" } | { name: "ready" } | { name: "errors"; errors: FieldError[] } | { name: "failed"; message: string } | { name: "saving" };

/** Shows what will change, asks the server first (dry run) and puts its field errors at their fields. */
export function ReviewScreen(p: ReviewScreenProps) {
  const save = useSaveConfigObject(p.kind, p.namespace, p.name);
  const create = useCreateConfigObject(p.kind, p.namespace);
  const [phase, setPhase] = useState<Phase>({ name: "checking" });
  const [attempt, setAttempt] = useState(0);
  const heading = useRef<HTMLHeadingElement>(null);
  const changes = useMemo(() => changesBetween(p.base, p.text), [p.base, p.text]);
  const { onConflict, onFieldErrors } = p;

  const send = async (dryRun: boolean): Promise<ConfigObject | null> => {
    try {
      const r = p.create ? await create.mutateAsync({ name: p.name, yaml: p.text, dryRun }) : await save.mutateAsync({ yaml: p.text, resourceVersion: p.baseRv, dryRun });
      if (!r.ok) {
        setPhase({ name: "errors", errors: r.fieldErrors });
        onFieldErrors(r.fieldErrors);
        return null;
      }
      return r.object;
    } catch (e) {
      if (isApiError(e) && e.code === "conflict" && e.current) onConflict(e.current as ConfigObject);
      else setPhase({ name: "failed", message: isApiError(e) ? `${e.message}${e.detail ? ` ${e.detail}` : ""}` : "The server did not answer." });
      return null;
    }
  };

  useEffect(() => {
    let live = true;
    // Asked after the first paint, so the "checking" state is what the person sees first.
    void Promise.resolve().then(() => send(true)).then((o) => {
      if (live && o) setPhase({ name: "ready" });
    });
    return () => {
      live = false;
    };
    // The dry run is asked once per visit and per retry.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [attempt]);

  useEffect(() => heading.current?.focus(), []);

  const doSave = async () => {
    setPhase({ name: "saving" });
    const o = await send(false);
    if (o) p.onSaved(o);
  };

  const path = `${p.kind}/${p.name}.yaml`;
  return (
    <div className="object-review">
      <h2 ref={heading} tabIndex={-1} className="type-title-large object-review__title">
        {p.create ? "Review and create" : "Review and save"}
      </h2>
      <p className="type-body-medium">{p.create ? `New ${p.kind} ${p.name}.` : `${changeLabel(Math.max(1, changes.length))}.`}</p>
      {!p.create && changes.length > 0 && (
        <ul className="object-review__paths">
          {changes.map((c) => (
            <li key={pathText(c.path)}>
              <code>{pathText(c.path)}</code>
            </li>
          ))}
        </ul>
      )}
      {p.managedSource === "unknown" && (
        <Banner {...NOTE} tone="warning" title="This may be managed from git">
          The next deploy can undo this change. Save it only if that is fine, or change it in git as well.
        </Banner>
      )}
      {phase.name === "checking" && <Progress label="Checking with the server" />}
      {phase.name === "checking" && <p className="type-body-medium">Checking with the server...</p>}
      {phase.name === "errors" && (
        <section className="object-review__errors" aria-label="Field errors">
          <h3 className="type-title-small">The server does not accept this yet</h3>
          <ul>
            {phase.errors.map((e) => (
              <li key={`${e.path}${e.message}`}>
                <button type="button" className="problems__go" onClick={() => p.onGoToField(e.path)}>
                  {e.path ? <><Isolate>{e.path}</Isolate>: </> : ""}<Isolate>{e.message}</Isolate>
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
      {phase.name === "failed" && (
        <Banner {...NOTE} tone="error" title="Could not check this" actions={<Button variant="text" onClick={() => {
                setPhase({ name: "checking" });
                setAttempt(attempt + 1);
              }}>Try again</Button>}>
          {phase.message}
        </Banner>
      )}
      <DiffBlock path={path} before={p.base} after={p.text} label="Changes to save" added={p.create} />
      <div className="object-review__actions">
        <Button variant="outlined" onClick={p.onBack}>
          Back to editing
        </Button>
        <Button variant="filled" disabled={phase.name !== "ready"} disabledInteractive onClick={() => void doSave()}>
          {p.create ? "Create" : "Save"}
        </Button>
      </div>
    </div>
  );
}
