import { useBlocker } from "@tanstack/react-router";
import { useDeferredValue, useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { isApiError } from "@/api";
import type { FieldError, JsonSchema } from "@/api";
import { Banner, Button, Dialog, Tabs, useSnackbar } from "@/ui";
import { FormCtx } from "../settings/form/context";
import type { FormOps } from "../settings/form/context";
import { changeCount, changesBetween, describeChange } from "../settings/model/changes";
import { appendAt, moveAt, offsetAt, removeAt, renameKeyAt, setAt, setFromYaml, toJS } from "../settings/model/doc";
import { pathText } from "../settings/model/path";
import type { Path } from "../settings/model/path";
import { rootSchema } from "../settings/model/schema";
import { serverProblems, validateText } from "../settings/model/validate";
import { canRedo, canUndo } from "../settings/model/history";
import { textOf, useEditorState } from "../settings/state";
import { YamlView } from "../settings/yaml/YamlView";
import "../settings/settings.css";
import { ChangeBar } from "./ChangeBar";
import { docText, specOf } from "./specdoc";

export interface SpecEditorProps {
  kind: "Webhook" | "Schedule";
  name: string;
  /** What the server has now. A new version while there are edits becomes the "changed somewhere else" banner. */
  spec: Record<string, unknown>;
  version: string;
  /** The schema of the spec, or null: the YAML is then not checked here, only by the server. */
  schema: JsonSchema | null;
  readOnly: boolean;
  /** Writes against `version`; rejects with the ApiError. */
  save: (spec: Record<string, unknown>, version: string) => Promise<{ spec: Record<string, unknown>; version: string }>;
  /** A 409 gave the server's current object: put it where `spec` and `version` come from. */
  onConflict: (current: unknown) => void;
  /** The form, drawn inside the editor's form context. */
  children: ReactNode;
}

const NO_ERRORS: FieldError[] = [];

/**
 * The Form and YAML views of one spec, over one text, with the bar for saving it. Every edit is an edit of the text
 * (the shared editor of Settings), so a field this form does not know stays exactly as it is.
 */
export function SpecEditor({ kind, name, spec, version, schema, readOnly, save, onConflict, children }: SpecEditorProps) {
  const snackbar = useSnackbar();
  const [state, dispatch] = useEditorState(docText(kind, name, spec), version);
  const text = textOf(state);
  const dirty = text !== state.base;
  const [tab, setTab] = useState<"form" | "yaml">("form");
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [outside, setOutside] = useState<{ text: string; version: string } | null>(null);
  const [serverErrors, setServerErrors] = useState<{ forText: string; list: FieldError[] }>({ forText: "", list: [] });
  const [goTo, setGoTo] = useState<{ offset: number; id: number } | null>(null);
  const goId = useRef(0);
  const saveInFlight = useRef(false);
  const textRef = useRef(text);
  const dirtyRef = useRef(dirty);
  const baseRvRef = useRef(state.baseRv);
  useEffect(() => {
    textRef.current = text;
    dirtyRef.current = dirty;
    baseRvRef.current = state.baseRv;
  });

  useEffect(() => {
    if (saveInFlight.current || version === baseRvRef.current) return;
    const theirs = docText(kind, name, spec);
    if (!dirtyRef.current || theirs === textRef.current) {
      dispatch({ type: "adopt", yaml: theirs, rv: version });
      setOutside(null);
    } else setOutside({ text: theirs, version });
  }, [kind, name, spec, version, dispatch]);

  const blocker = useBlocker({ shouldBlockFn: () => dirtyRef.current, enableBeforeUnload: () => dirtyRef.current, withResolver: true });

  const deferred = useDeferredValue(text);
  const root = useMemo(() => rootSchema(schema ?? { type: "object" }), [schema]);
  const validation = useMemo(() => validateText(deferred, root), [deferred, root]);
  const js = useMemo(() => (validation.syntax.length ? null : toJS(deferred)), [deferred, validation.syntax.length]);
  const fromServer = serverErrors.forText === text ? serverErrors.list : NO_ERRORS;
  const problems = [...validation.problems, ...serverProblems(text, [...fromServer])];
  const problemMap = new Map<string, string[]>();
  for (const p of problems) problemMap.set(pathText(p.path), [...(problemMap.get(pathText(p.path)) ?? []), p.message]);

  const ops = useMemo<FormOps>(
    () => ({
      set: (p, v, key) => dispatch({ type: "edit", fn: (t) => setAt(t, p, v), key }),
      remove: (p) => dispatch({ type: "edit", fn: (t) => removeAt(t, p) }),
      append: (p, v) => dispatch({ type: "edit", fn: (t) => appendAt(t, p, v) }),
      move: (p, d) => dispatch({ type: "edit", fn: (t) => moveAt(t, p, d) }),
      rename: (p, n) => dispatch({ type: "edit", fn: (t) => renameKeyAt(t, p, n) }),
      setYaml: (p, snippet) => {
        const r = setFromYaml(textRef.current, p, snippet);
        if (r.error) return r.error;
        dispatch({ type: "set", text: r.text });
        return undefined;
      },
    }),
    [dispatch],
  );

  const showInYaml = (target: Path | { offset: number }) => {
    const offset = Array.isArray(target) ? offsetAt(textRef.current, target as Path) : (target as { offset: number }).offset;
    setTab("yaml");
    setGoTo({ offset, id: ++goId.current });
  };

  const doSave = async () => {
    const read = specOf(text);
    if (!read.ok) return setSaveError(read.error);
    if (read.name !== name) return setSaveError(`The name cannot change here. Use Copy as new to make ${read.name || "another one"}.`);
    setSaving(true);
    setSaveError(null);
    saveInFlight.current = true;
    try {
      const saved = await save(read.spec, state.baseRv);
      dispatch({ type: "adopt", yaml: docText(kind, name, saved.spec), rv: saved.version });
      setServerErrors({ forText: "", list: [] });
      snackbar.show({ message: "Saved" });
    } catch (e) {
      saveInFlight.current = false;
      if (isApiError(e) && e.code === "conflict") onConflict(e.current);
      else {
        if (isApiError(e) && e.fields.length > 0) setServerErrors({ forText: text, list: [...e.fields] });
        setSaveError(`${e instanceof Error ? e.message : "Something went wrong."} Your changes are still here.`);
      }
    } finally {
      saveInFlight.current = false;
      setSaving(false);
    }
  };

  const syntaxBroken = validation.syntax.length > 0;
  const count = changeCount(state.base, text);
  const theirChanges = outside ? changesBetween(state.base, outside.text) : [];
  const blockedReason = outside
    ? "Choose Use theirs or Keep mine first."
    : syntaxBroken
      ? "Fix the YAML first."
      : problems.length > 0
        ? "Fix the fields marked with an error first."
        : undefined;
  const singular = kind.toLowerCase();

  return (
    <div className="trg-editor">
      {outside && (
        <Banner
          tone="warning"
          className="trg-banner"
          title={`This ${singular} was changed somewhere else`}
          actions={
            <>
              <Button
                variant="text"
                onClick={() => {
                  dispatch({ type: "adopt", yaml: outside.text, rv: outside.version });
                  setOutside(null);
                }}
              >
                Use theirs
              </Button>
              <Button
                variant="text"
                onClick={() => {
                  dispatch({ type: "adopt", yaml: outside.text, rv: outside.version, keepText: text });
                  setOutside(null);
                }}
              >
                Keep mine
              </Button>
            </>
          }
        >
          Your changes are still here. Use theirs drops them. Keep mine saves them over the new version.
          {theirChanges.length > 0 && (
            <details className="type-body-small">
              <summary>What they changed</summary>
              <ul>
                {theirChanges.map((c) => (
                  <li key={describeChange(c)}>{describeChange(c)}</li>
                ))}
              </ul>
            </details>
          )}
        </Banner>
      )}
      {saveError && (
        <Banner tone="error" className="trg-banner" title="Could not save">
          {saveError}
        </Banner>
      )}
      <Tabs
        label="Edit as"
        value={tab}
        onChange={(v) => setTab(v as "form" | "yaml")}
        tabs={[
          { value: "form", label: "Form" },
          { value: "yaml", label: "YAML" },
        ]}
      />
      <div className="editor__panel" role="tabpanel" id={`panel-${tab}`} aria-labelledby={`tab-${tab}`}>
        {tab === "form" ? (
          syntaxBroken ? (
            <Banner tone="error" title="The YAML cannot be read" actions={<Button variant="text" onClick={() => showInYaml({ offset: validation.syntax[0]!.from })}>Show in YAML</Button>}>
              Line {validation.syntax[0]!.line}: {validation.syntax[0]!.message}. The form is off until this is fixed.
            </Banner>
          ) : (
            <FormCtx value={{ js, ops, problems: problemMap, readOnly, refNames: () => [], secretShapes: () => [], showInYaml: (p) => showInYaml(p) }}>
              <div className="form">{children}</div>
            </FormCtx>
          )
        ) : (
          <YamlView
            text={text}
            onChange={(t) => dispatch({ type: "set", text: t, key: "yaml" })}
            onUndo={() => dispatch({ type: "undo" })}
            onRedo={() => dispatch({ type: "redo" })}
            readOnly={readOnly}
            label={`YAML of ${name}`}
            syntax={validation.syntax}
            problems={problems}
            goTo={goTo}
            onGoTo={(offset) => setGoTo({ offset, id: ++goId.current })}
          />
        )}
      </div>
      {!readOnly && (canUndo(state.history) || canRedo(state.history)) && (
        <div className="trg-undo">
          <Button variant="text" size="small" disabled={!canUndo(state.history)} onClick={() => dispatch({ type: "undo" })}>
            Undo
          </Button>
          <Button variant="text" size="small" disabled={!canRedo(state.history)} onClick={() => dispatch({ type: "redo" })}>
            Redo
          </Button>
        </div>
      )}
      {dirty && !readOnly && <ChangeBar count={count} saving={saving} onDiscard={() => { dispatch({ type: "discard" }); setSaveError(null); }} onSave={() => void doSave()} blockedReason={blockedReason} />}
      <Dialog
        open={blocker.status === "blocked"}
        alert
        title="Leave without saving?"
        onClose={() => blocker.reset?.()}
        actions={
          <>
            <Button variant="text" onClick={() => blocker.reset?.()}>
              Keep editing
            </Button>
            <Button variant="filled" onClick={() => blocker.proceed?.()}>
              Leave
            </Button>
          </>
        }
      >
        <p className="type-body-medium">
          You have {count} unsaved {count === 1 ? "change" : "changes"} to {name}. Leaving drops them.
        </p>
      </Dialog>
    </div>
  );
}
