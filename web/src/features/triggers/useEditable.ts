import { useCallback, useMemo, useState } from "react";

/**
 * A form on top of a server object that can change under it (the event stream, a helper session over MCP).
 *
 * - Nothing edited: the form shows the server's current values and follows them.
 * - Something edited: the form keeps the version it started from (`baseVersion`). If the server moves past it,
 *   `stale` is true and `theirs` holds what the server has now. "Use theirs" (takeTheirs) drops the edits, "Keep mine" keeps them
 *   and re-bases them on the new version, so the next save is not refused.
 */
export interface Editable<F> {
  value: F;
  set: (patch: Partial<F>) => void;
  /** The keys that differ from the version the form started from. */
  changed: (keyof F)[];
  dirty: boolean;
  baseVersion: number;
  stale: boolean;
  /** The server's values now, when they moved past `baseVersion` while there are edits. */
  theirs: F | null;
  discard: () => void;
  takeTheirs: () => void;
  keepMine: () => void;
}

interface Snapshot<F> {
  form: F;
  version: number;
}

export function useEditable<F extends object>(server: F, serverVersion: number): Editable<F> {
  const [edits, setEdits] = useState<Partial<F>>({});
  const [base, setBase] = useState<Snapshot<F> | null>(null);

  // While nothing is edited the base is the server itself; once edited it stays where it was.
  const keys = Object.keys(edits) as (keyof F)[];
  const start: Snapshot<F> = base ?? { form: server, version: serverVersion };
  const value = useMemo(() => ({ ...start.form, ...edits }), [start.form, edits]);
  const changed = keys.filter((k) => !same(edits[k], start.form[k]));
  const dirty = changed.length > 0;
  const stale = dirty && serverVersion !== start.version;

  const set = useCallback(
    (patch: Partial<F>) => {
      setBase((b) => b ?? { form: server, version: serverVersion });
      setEdits((e) => ({ ...e, ...patch }));
    },
    [server, serverVersion],
  );
  const discard = useCallback(() => {
    setEdits({});
    setBase(null);
  }, []);
  const keepMine = useCallback(() => setBase({ form: server, version: serverVersion }), [server, serverVersion]);

  return {
    value,
    set,
    changed,
    dirty,
    baseVersion: start.version,
    stale,
    theirs: stale ? server : null,
    discard,
    takeTheirs: discard,
    keepMine,
  };
}

function same(a: unknown, b: unknown): boolean {
  return Array.isArray(a) && Array.isArray(b) ? a.length === b.length && a.every((x, i) => x === b[i]) : a === b;
}
