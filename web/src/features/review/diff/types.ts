import type { ReactNode } from "react";

export type DiffMode = "unified" | "split";
export type DiffSide = "old" | "new";

/** One changed file. `diff` is unified diff text; undefined means "not loaded yet", null means "nothing to show". */
export interface DiffFile {
  path: string;
  oldPath?: string | null;
  /** added, modified, deleted or renamed; anything else is treated as modified */
  status?: string;
  additions: number;
  deletions: number;
  binary?: boolean;
  generated?: boolean;
  tooLarge?: boolean;
  /** kept in Git LFS: sizes instead of a diff */
  lfs?: { oldSize: number | null; newSize: number | null } | null;
  diff?: string | null;
  /** Changes when the content may have changed (the head commit). Part of every cache key. */
  rev?: string;
}

/** A line, or a range of lines on one side. `line` is the last line of a range. */
export interface LineRef {
  path: string;
  side: DiffSide;
  line: number;
  startLine?: number;
}

export interface DiffComment extends LineRef {
  id: string;
  body: string;
  /** shown on the card, for example "You" */
  author?: string;
  /** the line it sits on changed in a newer version */
  outdated?: boolean;
}

export interface DiffViewProps {
  files: DiffFile[];
  mode?: DiffMode;
  /** Wrap long lines with a hanging indent. Off scrolls each file sideways. Default on. */
  wrap?: boolean;
  /** Treat lines that differ only in white space as unchanged. */
  ignoreWhitespace?: boolean;
  comments?: DiffComment[];
  /** A line number was activated (tap, click, Enter). Without it, or with readOnly, lines are not interactive. */
  onComment?: (target: LineRef) => void;
  /** The Edit and Delete buttons of a comment card. Without them the card is read only. */
  onEditComment?: (comment: DiffComment) => void;
  onDeleteComment?: (comment: DiffComment) => void;
  readOnly?: boolean;
  /** In place editor shown under the line of `target` (wide windows). */
  composer?: { target: LineRef; node: ReactNode } | null;
  /** Lines marked as the target of the open comment. */
  highlight?: LineRef | null;
  /** Paths that are folded. Without it the view keeps its own state, starting from each file's fold reason. */
  folded?: ReadonlySet<string>;
  onFoldedChange?: (path: string, folded: boolean) => void;
  /** Right side of each file header, for example a Viewed checkbox. */
  fileActions?: (file: DiffFile) => ReactNode;
  /** Fetches the diff of a file whose `diff` is undefined. */
  loadDiff?: (file: DiffFile) => Promise<string | null>;
  /** Fetches the old side of a file so hidden lines can be shown. Without it hunk headers are plain separators. */
  /** the old text of a file; `cut` says it is not the whole file */
  loadSource?: (file: DiffFile) => Promise<{ text: string; cut: "truncated" | "binary" | null }>;
  /** Render every file body at once instead of when it comes near the screen. For tests and short lists. */
  eager?: boolean;
  /** Names the list of files for assistive technology. */
  label?: string;
  className?: string;
}
