import { showBidi } from "@/ui";
import { Decoration, Diff, Hunk, expandFromRawCode, getCollapsedLinesCountBetween, markEdits, tokenize } from "react-diff-view";
import type { ChangeData, ChangeEventArgs, GutterOptions, HunkData, RenderToken } from "react-diff-view";
import { Fragment, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import { Button } from "@/ui";
import { CommentCard } from "./CommentCard";
import { changeKeyOf, changedLineCount, ignoreWhitespaceChanges, inRange, kindWord, lineOn, parsePatch, refKey, sideOf } from "./patch";
import { fileAnchor } from "./fold";
import { languageFor } from "./language";
import { useHighlighter } from "./useSyntax";
import type { DiffComment, DiffFile, DiffMode, DiffSide, LineRef } from "./types";

const EXPAND_STEP = 20;
/** Past this many changed lines highlighting and word marks are skipped: plain text keeps the page responsive. */
const HIGHLIGHT_LIMIT = 4000;
const MARK_LIMIT = 3000;

export interface FileBodyProps {
  file: DiffFile;
  /** The parsed hunks of the file at this revision. */
  initial: HunkData[];
  mode: DiffMode;
  wrap: boolean;
  ignoreWhitespace: boolean;
  comments: DiffComment[];
  composer: { target: LineRef; node: ReactNode } | null;
  highlight: LineRef | null;
  interactive: boolean;
  onComment?: (target: LineRef) => void;
  onEditComment?: (c: DiffComment) => void;
  onDeleteComment?: (c: DiffComment) => void;
  loadSource?: (file: DiffFile) => Promise<{ text: string; cut: "truncated" | "binary" | null }>;
}

type Token = { type: string; value?: string; children?: Token[] };

function plainText(t: Token): string {
  return t.value ?? (t.children ?? []).map(plainText).join("");
}

/** A changed word that is only white space (new indentation) is not marked: a block of color there says nothing. */
const HIDDEN_MARK = /\[REDACTED:([a-z-]+)(?::(\d+))?\]/g;
const HIDDEN_NAME: Record<string, string> = { github: "GitHub token", gitlab: "GitLab token", aws: "AWS key", anthropic: "Anthropic key", openai: "OpenAI key", slack: "Slack token", jwt: "login token", authorization: "login header", "private-key": "private key" };

/** The server's marker for a hidden secret, as a small mark that is visibly not part of the code. */
function withHiddenMarks(text: string): ReactNode {
  const parts: ReactNode[] = [];
  let at = 0;
  for (const m of text.matchAll(HIDDEN_MARK)) {
    if (m.index > at) parts.push(text.slice(at, m.index));
    parts.push(
      <span key={m.index} className="diff-hidden" title="Hidden: the diff does not show it">
        {`hidden: ${HIDDEN_NAME[m[1]!] ?? "secret"}${m[2] ? `, ${m[2]} characters` : ""}`}
      </span>,
    );
    at = m.index + m[0].length;
  }
  if (parts.length === 0) return text;
  if (at < text.length) parts.push(text.slice(at));
  return parts;
}

const renderToken: RenderToken = (token, renderDefault, i) => {
  if (token.type === "text" && typeof token.value === "string" && token.value.includes("[REDACTED:")) return withHiddenMarks(token.value);
  if (token.type === "edit" && plainText(token as Token).trim() === "") return plainText(token as Token);
  return renderDefault(token, i);
};

function isCoarse(): boolean {
  return typeof window !== "undefined" && window.matchMedia?.("(pointer: coarse)").matches === true;
}

function expandId(path: string, key: string): string {
  return `${fileAnchor(path)}-x${key.replace(/[^A-Za-z0-9]/g, "_")}`;
}

function hunkKey(h: HunkData): string {
  return `-${h.oldStart},${h.oldLines} +${h.newStart},${h.newLines}`;
}

export function FileBody(props: FileBodyProps) {
  const { file, initial, mode, wrap, ignoreWhitespace, comments, composer, highlight, interactive, onComment, onEditComment, onDeleteComment, loadSource } = props;
  const [hunks, setHunks] = useState<HunkData[]>(initial);
  const sourceLines = useRef<string[] | null>(null);
  const [totalOld, setTotalOld] = useState<number | null>(null);
  const [sourceError, setSourceError] = useState(false);
  const [sourceCut, setSourceCut] = useState<"truncated" | "binary" | null>(null);

  const shown = useMemo(() => (ignoreWhitespace ? ignoreWhitespaceChanges(hunks) : hunks), [hunks, ignoreWhitespace]);
  const changed = useMemo(() => changedLineCount(shown), [shown]);
  const language = languageFor(file.path);
  const highlighter = useHighlighter(language, changed <= HIGHLIGHT_LIMIT);

  const tokens = useMemo(() => {
    if (shown.length === 0) return null;
    const enhancers = changed <= MARK_LIMIT ? [markEdits(shown, { type: "block" })] : [];
    const wantsColors = highlighter !== null && language !== null;
    const hasHidden = shown.some((h) => h.changes.some((c) => c.content.includes("[REDACTED:")));
    if (!wantsColors && enhancers.length === 0 && !hasHidden) return null;
    try {
      return tokenize(shown, wantsColors ? { highlight: true, refractor: highlighter as never, language: language!, enhancers } : { highlight: false, enhancers });
    } catch {
      return null;
    }
  }, [shown, changed, highlighter, language]);

  // Callbacks are read through a ref so the table does not re-render when a parent re-renders.
  const live = useRef({ onComment, path: file.path, mode });
  useLayoutEffect(() => {
    live.current = { onComment, path: file.path, mode };
  });

  const renderGutter = useCallback(
    ({ change, side }: GutterOptions) => {
      const m = live.current.mode;
      if (m === "unified" && side === "old") return null;
      const lineSide: DiffSide = m === "unified" ? sideOf(change) : side;
      const n = lineOn(change, lineSide);
      if (n === null) return null;
      const word = kindWord(change);
      const name = `${word} line ${n}`;
      if (!interactive) {
        return (
          <span className="diff-lineno">
            <span aria-hidden="true">{n}</span>
            <span className="visually-hidden">{name}</span>
          </span>
        );
      }
      const ref: LineRef = { path: live.current.path, side: lineSide, line: n };
      return (
        <button type="button" className="diff-lineno diff-lineno--button" data-line-ref={refKey(ref)} aria-label={`Comment on ${name}`} onClick={() => live.current.onComment?.(ref)}>
          {n}
        </button>
      );
    },
    [interactive],
  );

  // A tap anywhere on a line comments on it, on touch screens only and not while text is selected.
  const codeEvents = useMemo(
    () =>
      interactive
        ? {
            onClick: ({ change }: ChangeEventArgs) => {
              if (!change || !isCoarse() || !window.getSelection()?.isCollapsed) return;
              const side = sideOf(change);
              const n = lineOn(change, side);
              if (n !== null) live.current.onComment?.({ path: live.current.path, side, line: n });
            },
          }
        : undefined,
    [interactive],
  );

  const generateLineClassName = useCallback(
    ({ changes, defaultGenerate }: { changes: ChangeData[]; defaultGenerate: () => string }) => {
      const base = defaultGenerate();
      const target = highlight && highlight.path === file.path && changes.some((c) => c && inRange(c, highlight));
      return target ? `${base} diff-line--target` : base;
    },
    [highlight, file.path],
  );

  // Comments under their lines. Those whose line is not in the hunks shown are listed above the table.
  const { widgets, loose } = useMemo(() => {
    const byKey = new Map<string, ReactNode[]>();
    const loose: DiffComment[] = [];
    const add = (key: string, node: ReactNode) => byKey.set(key, [...(byKey.get(key) ?? []), node]);
    for (const c of comments) {
      const key = changeKeyOf(shown, c.side, c.line);
      if (key) add(key, <CommentCard key={c.id} comment={c} onEdit={onEditComment} onDelete={onDeleteComment} />);
      else loose.push(c);
    }
    if (composer && composer.target.path === file.path) {
      const key = changeKeyOf(shown, composer.target.side, composer.target.line);
      if (key) add(key, <Fragment key="composer">{composer.node}</Fragment>);
    }
    const widgets: Record<string, ReactNode> = {};
    for (const [key, nodes] of byKey) widgets[key] = <div className="diff-thread">{nodes}</div>;
    return { widgets, loose };
  }, [comments, composer, shown, file.path, onEditComment, onDeleteComment]);

  const canExpand = !!loadSource && file.status !== "added" && file.status !== "deleted";

  const expand = useCallback(
    async (start: number, end: number) => {
      if (!loadSource) return;
      try {
        if (!sourceLines.current) {
          const src = await loadSource(file);
          if (src.cut) {
            setSourceCut(src.cut);
            return;
          }
          const lines = showBidi(src.text).split("\n");
          if (lines.length > 0 && lines[lines.length - 1] === "") lines.pop();
          sourceLines.current = lines;
          setTotalOld(lines.length);
        }
        setSourceError(false);
        setHunks((h) => expandFromRawCode(h, sourceLines.current!, start, end));
      } catch {
        setSourceError(true);
      }
    },
    [loadSource, file],
  );

  // Keep focus where the person is when a button disappears after expanding.
  const rootRef = useRef<HTMLDivElement>(null);
  const focusAfter = useRef<string | null>(null);
  useEffect(() => {
    const id = focusAfter.current;
    if (!id) return;
    focusAfter.current = null;
    const el = document.getElementById(id) ?? rootRef.current?.querySelector<HTMLElement>(".diff-gap__row m3e-button");
    el?.focus({ preventScroll: true });
  }, [shown]);

  const children = (list: HunkData[]) => {
    const out: ReactNode[] = [];
    list.forEach((h, i) => {
      const prev = i > 0 ? list[i - 1]! : null;
      const gap = getCollapsedLinesCountBetween(prev, h);
      const start = prev ? prev.oldStart + prev.oldLines : 1;
      // A whole new file has nothing before it: no "@@ -0,0 +1,6 @@" line
      if (i === 0 && h.oldStart === 0) {
        out.push(<Hunk key={hunkKey(h)} hunk={h} />);
        return;
      }
      out.push(
        <Decoration key={`gap-${hunkKey(h)}`} className="diff-gap">
          <HunkHeader
            text={h.content}
            gap={gap}
            canExpand={canExpand && gap > 0}
            onExpand={() => {
              const from = gap <= EXPAND_STEP ? start : h.oldStart - EXPAND_STEP;
              focusAfter.current = expandId(file.path, hunkKey(h));
              void expand(from, h.oldStart);
            }}
            id={expandId(file.path, hunkKey(h))}
            first={i === 0}
          />
        </Decoration>,
      );
      out.push(<Hunk key={hunkKey(h)} hunk={h} />);
    });
    const last = list[list.length - 1];
    if (last && canExpand && totalOld !== null) {
      const end = last.oldStart + last.oldLines;
      const left = totalOld - end + 1;
      if (left > 0) {
        out.push(
          <Decoration key="tail" className="diff-gap">
            <HunkHeader
              text=""
              gap={left}
              canExpand
              tail
              id={expandId(file.path, "tail")}
              first={false}
              onExpand={() => {
                focusAfter.current = expandId(file.path, "tail");
                void expand(end, Math.min(end + (left <= EXPAND_STEP ? left : EXPAND_STEP), totalOld + 1));
              }}
            />
          </Decoration>,
        );
      }
    } else if (last && canExpand && totalOld === null) {
      out.push(
        <Decoration key="tail" className="diff-gap">
          <HunkHeader text="" gap={EXPAND_STEP + 1} canExpand tail id={expandId(file.path, "tail")} first={false} onExpand={() => void expand(last.oldStart + last.oldLines, last.oldStart + last.oldLines + EXPAND_STEP)} />
        </Decoration>,
      );
    }
    return out as never;
  };

  const diffType = file.status === "added" ? "add" : file.status === "deleted" ? "delete" : file.status === "renamed" ? "rename" : "modify";

  return (
    <div ref={rootRef} className="diff-file__table" data-wrap={wrap ? "" : undefined} data-mode={mode}>
      {sourceCut && (
        <p className="diff-note type-body-small" role="status">
          {sourceCut === "binary" ? "This file is not text, so the lines around the change cannot be shown." : "The server cut this file short, so the lines around the change are not shown. They would look like the whole file."}
        </p>
      )}
      {sourceError && (
        <p className="diff-note type-body-small" role="status">
          Could not load the lines around the change. Try again.
        </p>
      )}
      {loose.length > 0 && (
        <div className="diff-thread diff-thread--loose">
          <p className="type-label-medium diff-thread__title">Comments on lines that are not shown</p>
          {loose.map((c) => (
            <CommentCard key={c.id} comment={c} onEdit={onEditComment} onDelete={onDeleteComment} showLine />
          ))}
        </div>
      )}
      <div className="diff-scroll" tabIndex={wrap ? undefined : 0} role={wrap ? undefined : "group"} aria-label={wrap ? undefined : `Changes in ${file.path}, scrolls sideways`}>
        <Diff
          className="diff"
          viewType={mode}
          diffType={diffType}
          hunks={shown}
          tokens={tokens}
          renderToken={renderToken}
          generateLineClassName={generateLineClassName}
          renderGutter={renderGutter}
          codeEvents={codeEvents}
          widgets={widgets}
        >
          {children}
        </Diff>
      </div>
    </div>
  );
}

interface HunkHeaderProps {
  text: string;
  gap: number;
  canExpand: boolean;
  tail?: boolean;
  first: boolean;
  id: string;
  onExpand: () => void;
}

/** A quiet separator between hunks. With the full text available it offers more lines. */
function HunkHeader({ text, gap, canExpand, tail, first, id, onExpand }: HunkHeaderProps) {
  const label = gap <= EXPAND_STEP ? (gap === 1 ? "Show 1 hidden line" : `Show ${gap} hidden lines`) : `Show ${EXPAND_STEP} more lines`;
  const style = { "--diff-gap-lines": Math.min(gap, 9) } as CSSProperties;
  return (
    <div className="diff-gap__row" style={style} data-first={first ? "" : undefined}>
      {text && <span className="diff-gap__text type-label-small">{text}</span>}
      {canExpand && (
        <Button variant="text" size="small" id={id} onClick={onExpand} aria-label={tail ? `${label} at the end of the file` : label}>
          {label}
        </Button>
      )}
    </div>
  );
}

export { parsePatch };
