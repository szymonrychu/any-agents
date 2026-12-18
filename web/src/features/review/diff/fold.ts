import { lfsHidesDiff } from "./lfs";
import type { DiffFile } from "./types";

/** Files that are not worth reading by default start folded, with the reason said in words. */
export const LARGE_CHANGE_LINES = 500;

export function foldReason(file: DiffFile): string | null {
  if (file.binary) return "Binary file";
  if (file.tooLarge) return "Too large to show";
  if (lfsHidesDiff(file.status, file.lfs)) return "Large file kept in LFS";
  if (file.status === "deleted") return "Deleted file";
  const changed = file.additions + file.deletions;
  if (changed > LARGE_CHANGE_LINES) return `Large change, ${changed} lines`;
  return null;
}

/** Splits "a/b/c.yaml" into the folder with its trailing slash and the file name. */
export function splitPath(path: string): { dir: string; name: string } {
  const i = path.lastIndexOf("/");
  return i < 0 ? { dir: "", name: path } : { dir: path.slice(0, i + 1), name: path.slice(i + 1) };
}

/** A DOM id for a file section that is safe in selectors. */
export function fileAnchor(path: string): string {
  return `diff-file-${path.replace(/[^A-Za-z0-9_-]/g, "_")}`;
}
