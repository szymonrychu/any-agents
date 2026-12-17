import { useBlocker, useLocation, useNavigate } from "@tanstack/react-router";
import { useDeferredValue, useEffect, useMemo, useRef, useState } from "react";
import { isApiError, useCan, useConfigKinds, useConfigObject, useConfigObjects, useConfigSchema, useObjectNames, useDeleteConfigObject } from "@/api";
import type { ConfigCrd, ConfigObject, FieldError } from "@/api";
import { LoadProblem } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { atLeast, useBreakpoint } from "@/app/breakpoints";
import { useHideNavBar, usePageTitle } from "@/app/shellContext";
import { Banner, Button, IconButton, Menu, MenuItem, Progress, Skeleton, Tabs, useSnackbar } from "@/ui";
import { ConflictScreen } from "./ConflictScreen";
import { DeleteDialog, LeaveDialog } from "./dialogs";
import { FormView } from "./form/FormView";
import type { FormOps } from "./form/context";
import { changeLabel, changeCount, droppedFields } from "./model/changes";
import { appendAt, moveAt, offsetAt, removeAt, renameKeyAt, setAt, setFromYaml, toJS } from "./model/doc";
import { pathText } from "./model/path";
import type { Path } from "./model/path";
import { canRedo, canUndo } from "./model/history";
import { refKindsOf, rootSchema } from "./model/schema";
import { copyName, copyText, newObjectText } from "./model/template";
import { serverProblems, validateText } from "./model/validate";
import { ManagedLine, NOTE, StatusLine } from "./parts";
import { SecretView } from "./SecretView";
import { ReviewScreen } from "./ReviewScreen";
import { SECRETS, lowerTitle, changedLine, kindById, kindPath, nsSegment, objectPath, singular } from "./kinds";
import { textOf, useEditorState } from "./state";
import { useKeepFocusVisible, useKeyboardInset } from "./viewport";
import { YamlView } from "./yaml/YamlView";

/** Names of existing objects by Kind name, asked only for the kinds this form points at. */
function useRefNames(crd: ConfigCrd): (kind: string) => string[] {
  const all = useConfigKinds().data;
  const wanted = useMemo(() => refKindsOf(crd.schema.spec).flatMap((k) => all?.find((x) => x.kind === k) ?? []), [crd, all]);
  const byId = useObjectNames(wanted.map((k) => k.id));
  return useMemo(() => (kind: string) => byId[wanted.find((k) => k.kind === kind)?.id ?? ""] ?? [], [byId, wanted]);
}

const NO_ERRORS: FieldError[] = [];

function useDelayed(ms: number): boolean {
  const [on, setOn] = useState(false);
  useEffect(() => {
    const t = setTimeout(() => setOn(true), ms);
    return () => clearTimeout(t);
  }, [ms]);
  return on;
}

function Loading({ title }: { title: string }) {
  const show = useDelayed(300);
  return (
    <>
      <PaneHeader title={title} />
      {show && (
        <div className="editor-loading" aria-hidden>
          <Skeleton className="editor-loading__a" />
          <Skeleton className="editor-loading__b" />
          <Skeleton className="editor-loading__c" />
        </div>
      )}
    </>
  );
}

export default function ObjectEditor({ kindId, namespace, name }: { kindId: string; namespace: string; name: string }) {
  const kinds = useConfigKinds();
  const kind = kindById(kinds.data, kindId);
  const schema = useConfigSchema(kind && kind.id !== SECRETS ? kind.id : undefined);
  const isNew = name === "_new";
  const query = new URLSearchParams(useLocation().searchStr);
  const fromName = query.get("from");
  const obj = useConfigObject(isNew ? undefined : kindId, namespace, name);
  const from = useConfigObject(isNew && fromName ? kindId : undefined, namespace, fromName ?? undefined);
  const siblings = useConfigObjects(isNew ? kindId : undefined);
  const navigate = useNavigate();
  usePageTitle(`${isNew ? "New" : name} - ${kind?.title ?? "Settings"}`);
  const backToList = () => void navigate({ to: kindPath(kindId) });

  if (kinds.isError) return <Failed title={isNew ? "New object" : name} what="The kinds of settings did not load" error={kinds.error} retry={() => void kinds.refetch()} />;
  if (!kind) return kinds.isPending ? <Loading title={isNew ? "New object" : name} /> : <Problem title="This kind does not exist" detail={`The server has no kind called ${kindId}.`} />;
  if (kind.id === SECRETS) return <SecretView namespace={namespace} name={name} />;
  if (schema.isError) return <Failed title={isNew ? "New object" : name} what="The form of this kind did not load" error={schema.error} retry={() => void schema.refetch()} />;
  if (!schema.data) return <Loading title={isNew ? "New object" : name} />;
  const crd: ConfigCrd = { ...kind, schema: schema.data };
  if (isNew) {
    if (fromName && from.isPending) return <Loading title="New object" />;
    if (fromName && from.isError) return <Problem title="Could not load the object to copy" detail={from.error.message} />;
    const wanted = query.get("name") ?? copyName(fromName ?? "new", siblings.data?.map((s) => s.name) ?? []);
    const text = from.data ? copyText(from.data.yaml, wanted) : newObjectText(crd, wanted, namespace);
    return <Loaded key={`new/${kindId}`} crd={crd} namespace={namespace} object={null} initial={text} />;
  }
  if (obj.isPending) return <Loading title={name} />;
  if (obj.isError) {
    const gone = isApiError(obj.error) && obj.error.code === "not_found";
    if (!gone) return <Failed title={name} what="This object did not load" error={obj.error} retry={() => void obj.refetch()} back={backToList} />;
    return <Problem title="This object does not exist" detail={`${name} may have been deleted. Go back to the list to see what is left.`} back={backToList} />;
  }
  return <Loaded key={`${kindId}/${namespace}/${name}`} crd={crd} namespace={namespace} object={obj.data} initial={obj.data.yaml} />;
}

function Failed({ title, what, error, retry, back }: { title: string; what: string; error: unknown; retry: () => void; back?: () => void }) {
  return (
    <>
      <PaneHeader title={title} />
      <div className="editor-problem">
        <LoadProblem what={what} error={error} onRetry={retry} works="The rest of Settings still works." />
        {back && (
          <div className="page__actions">
            <Button variant="text" onClick={back}>
              Back to the list
            </Button>
          </div>
        )}
      </div>
    </>
  );
}

function Problem({ title, detail, retry, back }: { title: string; detail: string; retry?: () => void; back?: () => void }) {
  return (
    <>
      <PaneHeader title={title} />
      <div className="editor-problem">
        <p className="type-body-large">{detail}</p>
        <div className="page__actions">
          {retry && (
            <Button variant="tonal" onClick={retry}>
              Try again
            </Button>
          )}
          {back && (
            <Button variant="text" onClick={back}>
              Back to the list
            </Button>
          )}
        </div>
      </div>
    </>
  );
}

function Loaded({ crd, namespace, object, initial }: { crd: ConfigCrd; namespace: string; object: ConfigObject | null; initial: string }) {
  const kindName = crd.id;
  const label = singular(crd);
  const listPath = kindPath(crd.id);
  const canApply = useCan("resource_apply");
  const canDelete = useCan("resource_delete");
  const create = object === null;
  const [state, dispatch] = useEditorState(initial, object?.resourceVersion ?? "");
  const text = textOf(state);
  const base = state.base;
  const dirty = text !== base;
  const count = changeCount(base, text);

  const navigate = useNavigate();
  const snackbar = useSnackbar();
  const wide = atLeast(useBreakpoint(), "expanded");
  const refNames = useRefNames(crd);
  const [tab, setTab] = useState<"form" | "yaml">("form");
  const [mode, setMode] = useState<"edit" | "review" | "conflict">("edit");
  const [conflict, setConflict] = useState<ConfigObject | null>(null);
  const [serverErrors, setServerErrors] = useState<{ forText: string; list: FieldError[] }>({ forText: "", list: [] });
  const [goTo, setGoTo] = useState<{ offset: number; id: number } | null>(null);
  const [outside, setOutside] = useState<ConfigObject | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [dropped, setDropped] = useState<string[] | null>(null);
  const [deleting, setDeleting] = useState(false);
  const askedVersion = useRef<string | undefined>(undefined);
  const [deleteError, setDeleteError] = useState<string | undefined>();
  const goId = useRef(0);
  const leaving = useRef(false);
  const dirtyRef = useRef(dirty);
  const textRef = useRef(text);
  useEffect(() => {
    dirtyRef.current = dirty;
    textRef.current = text;
  });
  const root = useRef<HTMLDivElement>(null);
  const kb = useKeyboardInset();
  useKeepFocusVisible(root);
  useHideNavBar(true);

  const live = useConfigObject(create ? undefined : kindName, namespace, object?.name);
  const del = useDeleteConfigObject(kindName, namespace, object?.name ?? "");
  const readOnly = !canApply || (!create && !object.managedBy.writable);

  // ----- the stored object changed while this is open -----
  useEffect(() => {
    const o = live.data;
    if (create || !o || o.resourceVersion === state.baseRv) return;
    if (o.yaml === textRef.current) {
      dispatch({ type: "adopt", yaml: o.yaml, rv: o.resourceVersion });
      return;
    }
    if (!dirtyRef.current) {
      dispatch({ type: "adopt", yaml: o.yaml, rv: o.resourceVersion });
      setNotice(changedLine(o.changedBy));
    } else setOutside(o);
  }, [live.data, create, state.baseRv, dispatch]);

  // ----- leaving with changes asks once -----
  const blocker = useBlocker({ shouldBlockFn: () => !leaving.current && dirtyRef.current, enableBeforeUnload: () => dirtyRef.current && !leaving.current, withResolver: true });

  // ----- validation, kept off the typing path -----
  const deferred = useDeferredValue(text);
  const schema = useMemo(() => rootSchema(crd.schema.spec), [crd]);
  const validation = useMemo(() => validateText(deferred, schema), [deferred, schema]);
  const js = useMemo(() => (validation.syntax.length ? null : toJS(deferred)), [deferred, validation.syntax.length]);
  const serverList = serverErrors.forText === text ? serverErrors.list : NO_ERRORS;
  const problems = [...validation.problems, ...serverProblems(text, serverList)];
  const problemMap = new Map<string, string[]>();
  for (const p of problems) problemMap.set(pathText(p.path), [...(problemMap.get(pathText(p.path)) ?? []), p.message]);

  // ----- editing operations, all of them on the text -----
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
    setMode("edit");
    setTab("yaml");
    setGoTo({ offset, id: ++goId.current });
  };

  const onUndo = () => dispatch({ type: "undo" });
  const onRedo = () => dispatch({ type: "redo" });
  const onKey = (e: React.KeyboardEvent) => {
    if (!(e.metaKey || e.ctrlKey) || e.key.toLowerCase() !== "z" && e.key.toLowerCase() !== "y") return;
    if ((e.target as HTMLElement).closest(".cm-editor")) return;
    e.preventDefault();
    if (e.key.toLowerCase() === "y" || e.shiftKey) onRedo();
    else onUndo();
  };

  const finish = (to: string) => {
    leaving.current = true;
    void navigate({ to });
  };

  const saved = (o: ConfigObject) => {
    const lost = droppedFields(text, o.yaml);
    const done = create ? "Created" : "Saved";
    snackbar.show({ message: lost.length > 0 ? `${done}, but the server does not know ${lost.length === 1 ? "this field" : "these fields"} and removed ${lost.length === 1 ? "it" : "them"}: ${lost.join(", ")}` : done });
    if (lost.length > 0 && !create) setDropped(lost);
    if (create) return finish(objectPath(kindName, o.namespace, o.name));
    dispatch({ type: "adopt", yaml: o.yaml, rv: o.resourceVersion });
    setOutside(null);
    setNotice(null);
    setServerErrors({ forText: "", list: [] });
    setMode("edit");
  };

  const copyAsNew = () => {
    if (!object) return;
    void navigate({ href: `${listPath}/${nsSegment(namespace)}/_new?from=${encodeURIComponent(object.name)}` });
  };

  const editedName = create ? ((toJS(text) as { metadata?: { name?: string } } | null)?.metadata?.name ?? "") : object.name;
  const heading = create ? `New ${lowerTitle(label)}` : object.name;
  const syntaxBroken = validation.syntax.length > 0;

  if (mode === "review") {
    return (
      <div className="editor" ref={root}>
        <PaneHeader title={heading} subtitle={label} />
        <ReviewScreen
          kind={kindName}
          namespace={namespace}
          name={editedName || object?.name || "new"}
          create={create}
          base={create ? "" : base}
          baseRv={state.baseRv}
          text={text}
          managedSource={object?.managedBy.source ?? "console"}
          onBack={() => setMode("edit")}
          onFieldErrors={(list) => setServerErrors({ forText: text, list })}
          onGoToField={(path) => {
            setMode("edit");
            setTab("form");
            queueMicrotask(() => document.querySelector<HTMLElement>(`[data-field="${path.replace(/"/g, "")}"] input, [data-field="${path}"] textarea`)?.focus());
          }}
          onConflict={(o) => {
            setConflict(o);
            setMode("conflict");
          }}
          onSaved={saved}
        />
        <LeaveDialog open={blocker.status === "blocked"} onKeep={() => blocker.reset?.()} onLeave={() => blocker.proceed?.()} />
      </div>
    );
  }

  if (mode === "conflict" && conflict) {
    return (
      <div className="editor" ref={root}>
        <PaneHeader title={heading} subtitle={label} />
        <ConflictScreen
          kind={kindName}
          name={object?.name ?? editedName}
          base={base}
          mine={text}
          theirs={conflict}
          onBack={() => setMode("edit")}
          onUseTheirs={() => {
            dispatch({ type: "adopt", yaml: conflict.yaml, rv: conflict.resourceVersion });
            setOutside(null);
            setConflict(null);
            setMode("edit");
          }}
          onKeepMine={(merged) => {
            dispatch({ type: "adopt", yaml: conflict.yaml, rv: conflict.resourceVersion, keepText: merged });
            setOutside(null);
            setConflict(null);
            setMode("edit");
          }}
        />
        <LeaveDialog open={blocker.status === "blocked"} onKeep={() => blocker.reset?.()} onLeave={() => blocker.proceed?.()} />
      </div>
    );
  }

  const headerActions = (
    <>
      {wide && !readOnly && (canUndo(state.history) || canRedo(state.history)) && (
        <>
          <Button variant="text" size="small" disabled={!canUndo(state.history)} onClick={onUndo}>
            Undo
          </Button>
          <Button variant="text" size="small" disabled={!canRedo(state.history)} onClick={onRedo}>
            Redo
          </Button>
        </>
      )}
      {!create && (
        <Menu trigger={<IconButton icon="more_vert" label={`More actions for ${object.name}`} />}>
          {!wide && !readOnly && (
            <MenuItem disabled={!canUndo(state.history)} onSelect={onUndo}>
              Undo
            </MenuItem>
          )}
          {!wide && !readOnly && (
            <MenuItem disabled={!canRedo(state.history)} onSelect={onRedo}>
              Redo
            </MenuItem>
          )}
          {canApply && (
          <MenuItem icon="content_copy" onSelect={copyAsNew}>
            Copy as new
          </MenuItem>
          )}
          {object.managedBy.writable && canDelete && (
            <MenuItem
              icon="delete"
              onSelect={() => {
                askedVersion.current = object.resourceVersion;
                setDeleting(true);
              }}
            >
              Delete
            </MenuItem>
          )}
        </Menu>
      )}
    </>
  );

  return (
    <div className="editor" ref={root} onKeyDownCapture={onKey} style={{ "--kb-inset": `${kb}px` } as React.CSSProperties}>
      <PaneHeader title={heading} subtitle={label} actions={headerActions} />
      {!create && <StatusLine object={live.data ?? object} />}
      {!create && <ManagedLine object={object} onCopyAsNew={copyAsNew} canCopy={canApply} />}
      {!canApply && (
        <p className="managed type-body-medium" role="note">
          You can look at this but not change it.
        </p>
      )}
      {dropped && (
        <Banner {...NOTE} tone="warning" title={`${create ? "Created" : "Saved"}, but the server removed ${dropped.length === 1 ? "a field" : "fields"}`} actions={<Button variant="text" onClick={() => setDropped(null)}>Dismiss</Button>}>
          The server does not know {dropped.length === 1 ? "this field" : "these fields"} and removed {dropped.length === 1 ? "it" : "them"}: {dropped.join(", ")}.
        </Banner>
      )}
      {notice && (
        <Banner {...NOTE} tone="info" actions={<Button variant="text" onClick={() => setNotice(null)}>Dismiss</Button>}>
          {notice}. The form shows the new version.
        </Banner>
      )}
      {outside && (
        <div className="managed-box" role="note">
          <p className="type-title-small managed-box__title">{changedLine(outside.changedBy)}</p>
          <p className="type-body-medium managed-box__text">Your edits are still here and nothing was overwritten. Saving will ask which version to keep.</p>
          <div className="managed-box__actions">
            <Button
              variant="tonal"
              onClick={() => {
                setConflict(outside);
                setMode("conflict");
              }}
            >
              See what changed
            </Button>
          </div>
        </div>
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
          <FormView crd={crd} js={js} ops={ops} problems={problemMap} readOnly={readOnly} refNames={refNames} syntax={validation.syntax} onShowInYaml={showInYaml} />
        ) : (
          <YamlView text={text} onChange={(t) => dispatch({ type: "set", text: t, key: "yaml" })} onUndo={onUndo} onRedo={onRedo} readOnly={readOnly} label={`YAML of ${heading}`} syntax={validation.syntax} problems={problems} goTo={goTo} onGoTo={(offset) => setGoTo({ offset, id: ++goId.current })} />
        )}
      </div>
      {(dirty || create) && !readOnly && (
        <div className="savebar" data-snackbar-dock="" role="region" aria-label="Unsaved changes">
          <span className="savebar__count type-label-large">{create ? `New ${lowerTitle(label)}` : changeLabel(count)}</span>
          {syntaxBroken && <span className="savebar__why type-body-small" id="why-off">Fix the YAML first.</span>}
          <Button
            variant="text"
            onClick={() => {
              if (create) finish(listPath);
              else dispatch({ type: "discard" });
            }}
          >
            {create ? "Cancel" : "Discard"}
          </Button>
          <Button variant="filled" disabled={syntaxBroken || (create && !editedName)} disabledInteractive aria-describedby={syntaxBroken ? "why-off" : undefined} onClick={() => setMode("review")}>
            {create ? "Review and create" : "Review and save"}
          </Button>
        </div>
      )}
      {!create && (
        <DeleteDialog
          open={deleting}
          name={object.name}
          usedBy={(live.data ?? object).usedBy}
          busy={del.isPending}
          error={deleteError}
          onCancel={() => setDeleting(false)}
          onDelete={() => {
            setDeleteError(undefined);
            del.mutate(askedVersion.current, {
              onSuccess: () => {
                setDeleting(false);
                snackbar.show({ message: "Deleted" });
                finish(listPath);
              },
              onError: (e) => setDeleteError(isApiError(e) && e.code === "conflict" ? "It changed meanwhile, so it was not deleted. Close this and open it again to see the new version." : e.message),
            });
          }}
        />
      )}
      <LeaveDialog open={blocker.status === "blocked"} onKeep={() => blocker.reset?.()} onLeave={() => blocker.proceed?.()} />
      {del.isPending && <Progress label="Deleting" />}
    </div>
  );
}
