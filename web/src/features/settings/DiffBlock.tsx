import { useMemo } from "react";
import { DiffView } from "@/features/review/diff";
import { unifiedDiff } from "./model/lines";
import { withoutServerFields } from "./model/template";

/** The review diff of the reviews screen, fed with two YAML texts. */
export function DiffBlock({ path, before, after, label, added = false }: { path: string; before: string; after: string; label: string; added?: boolean }) {
  const file = useMemo(() => {
    const u = unifiedDiff(path, withoutServerFields(before), withoutServerFields(after));
    return { path, oldPath: added ? null : path, status: added ? "added" : "modified", additions: u.additions, deletions: u.deletions, diff: u.diff, rev: `${before.length}:${after.length}` };
  }, [path, before, after, added]);
  if (file.additions + file.deletions === 0) return <p className="type-body-medium">Only comments or layout differ.</p>;
  return <DiffView files={[file]} mode="unified" wrap readOnly eager label={label} />;
}
