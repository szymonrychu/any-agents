import { showBidi } from "@/ui";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import type { CSSProperties } from "react";
import { Button, IconButton, Skeleton } from "@/ui";
import { FileBody } from "./FileBody";
import { fileAnchor, foldReason, splitPath } from "./fold";
import { lfsHidesDiff, lfsWords } from "./lfs";
import { parsePatch } from "./patch";
import type { DiffComment, DiffFile, DiffViewProps } from "./types";
import "./diff.css";

function scrollParent(el: HTMLElement | null): HTMLElement | null {
  for (let p = el?.parentElement ?? null; p; p = p.parentElement) {
    const o = getComputedStyle(p).overflowY;
    if (o === "auto" || o === "scroll") return p;
  }
  return null;
}

/** True once the element has come within a screen and a half of the scrolling area, and stays true. */
function useNearScreen(ref: React.RefObject<HTMLElement | null>, eager: boolean): boolean {
  const [near, setNear] = useState(eager || typeof IntersectionObserver === "undefined");
  useEffect(() => {
    if (near) return;
    const el = ref.current;
    if (!el) return;
    const io = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          setNear(true);
          io.disconnect();
        }
      },
      { root: scrollParent(el), rootMargin: "1500px 0px" },
    );
    io.observe(el);
    return () => io.disconnect();
  }, [near, ref]);
  return near;
}

interface SectionProps extends DiffViewProps {
  file: DiffFile;
  isFolded: boolean;
  onToggle: () => void;
}

function Stats({ file }: { file: DiffFile }) {
  return (
    <span className="diff-file__stats type-label-medium">
      <span className="diff-file__add" aria-hidden="true">
        +{file.additions}
      </span>{" "}
      <span className="diff-file__del" aria-hidden="true">
        -{file.deletions}
      </span>
      <span className="visually-hidden">
        {file.additions} added, {file.deletions} removed
      </span>
    </span>
  );
}

function FileSection(props: SectionProps) {
  const { file, isFolded, onToggle, fileActions, loadDiff, eager, comments = [], composer, readOnly, onComment, mode = "unified", wrap = true, ignoreWhitespace = false, highlight = null } = props;
  const ref = useRef<HTMLElement>(null);
  const near = useNearScreen(ref, !!eager);
  const [fullName, setFullName] = useState(false);
  const base = useId();
  const headingId = `${fileAnchor(file.path)}-h`;
  const bodyId = `${fileAnchor(file.path)}-b`;
  const reason = foldReason(file);
  const { dir, name } = splitPath(file.path);
  const renamed = file.oldPath && file.oldPath !== file.path;

  const wantsBody = near && !isFolded;
  const cacheKey = `${file.path}@${file.rev ?? ""}`;
  const [attempt, setAttempt] = useState(0);
  const key = `${cacheKey}#${attempt}`;
  const [loaded, setLoaded] = useState<{ key: string; diff: string | null; error: string | null } | null>(null);
  const mine0 = loaded?.key === key ? loaded : null;
  const text = file.diff !== undefined ? file.diff : mine0 && !mine0.error ? mine0.diff : undefined;
  const failed = mine0?.error ?? null;
  const inLfs = lfsHidesDiff(file.lfs);
  const lfsLine = lfsWords(file.status, file.lfs);
  const unreadable = !!file.binary || !!file.tooLarge || inLfs;
  const inlineDiff = file.diff !== undefined;
  const fileRef = useRef(file);
  useEffect(() => {
    fileRef.current = file;
  });

  useEffect(() => {
    if (!wantsBody || unreadable || inlineDiff || !loadDiff) return;
    let cancelled = false;
    loadDiff(fileRef.current).then(
      (diff) => !cancelled && setLoaded({ key, diff, error: null }),
      (e: unknown) => !cancelled && setLoaded({ key, diff: null, error: e instanceof Error ? e.message : "The server did not answer." }),
    );
    return () => {
      cancelled = true;
    };
  }, [wantsBody, unreadable, key, loadDiff, inlineDiff]);

  const hunks = useMemo(() => (typeof text === "string" ? parsePatch(showBidi(text)) : null), [text]);
  const mine = useMemo(() => comments.filter((c: DiffComment) => c.path === file.path), [comments, file.path]);
  const interactive = !readOnly && !!onComment;

  const estimate = { "--diff-lines": Math.min(file.additions + file.deletions + 6, 40) } as CSSProperties;

  let body: React.ReactNode = null;
  if (wantsBody) {
    if (unreadable) {
      body = inLfs ? (
        <p className="diff-note type-body-medium">
          Large file kept in LFS{lfsLine ? `: ${lfsLine}` : ""}. Its changes cannot be shown as a diff here.
        </p>
      ) : (
        <p className="diff-note type-body-medium">{file.binary ? "This is a binary file. There is no text to show." : "This file is too large to show here."}</p>
      );
    } else if (failed) {
      body = (
        <div className="diff-note">
          <p className="type-body-medium">Could not load this file: {failed}</p>
          <Button variant="tonal" onClick={() => setAttempt((n) => n + 1)}>
            Try again
          </Button>
        </div>
      );
    } else if (hunks === null) {
      body = (
        <div className="diff-skeleton" style={estimate} aria-busy="true">
          <Skeleton />
        </div>
      );
    } else if (hunks.length === 0) {
      body = <p className="diff-note type-body-medium">{renamed ? "Renamed with no change to the content." : "No changes to show."}</p>;
    } else {
      body = (
        <FileBody
          key={cacheKey}
          file={file}
          initial={hunks}
          mode={mode}
          wrap={wrap}
          ignoreWhitespace={ignoreWhitespace}
          comments={mine}
          composer={composer ?? null}
          highlight={highlight}
          interactive={interactive}
          onComment={onComment}
          onEditComment={props.onEditComment}
          onDeleteComment={props.onDeleteComment}
          loadSource={props.loadSource}
        />
      );
    }
  }

  return (
    <section ref={ref} id={fileAnchor(file.path)} className="diff-file" aria-labelledby={headingId} data-path={file.path} data-folded={isFolded ? "" : undefined}>
      <div className="diff-file__header">
        <IconButton icon={isFolded ? "chevron_right" : "expand_more"} label={`Changes in ${name}`} aria-expanded={!isFolded} aria-controls={bodyId} onClick={onToggle} className="diff-file__fold" />
        <div className="diff-file__title">
          <h2 id={headingId} className="diff-file__name type-title-small">
            <button type="button" className="diff-file__path" data-full={fullName ? "" : undefined} onClick={() => setFullName((v) => !v)} aria-describedby={`${base}-hint`}>
              {dir && <span className="diff-file__dir">{dir}</span>}
              <span className="diff-file__base">{name}</span>
            </button>
          </h2>
          <span id={`${base}-hint`} className="visually-hidden">
            Press to show or shorten the full path
          </span>
          <p className="diff-file__sub type-label-medium">
            <Stats file={file} />
            {file.status === "renamed" || renamed ? <span className="diff-file__note">Renamed from {file.oldPath}</span> : null}
            {reason && <span className="diff-file__note">{reason}</span>}
            {lfsLine && <span className="diff-file__note">{lfsLine}</span>}
          </p>
        </div>
        {fileActions && <div className="diff-file__actions">{fileActions(file)}</div>}
      </div>
      <div id={bodyId} className="diff-file__body" hidden={isFolded}>
        {body}
      </div>
    </section>
  );
}

/**
 * A list of changed files as one scrolling column: sticky file headers, folding, lazy bodies, comments in place.
 * Unified or split, wrapped or scrolling sideways. Plain DOM and class names only, so it works under a strict
 * content security policy. The review screen and the settings editor both use it.
 */
export function DiffView(props: DiffViewProps) {
  const { files, folded, onFoldedChange, label = "Changed files", className } = props;
  const [own, setOwn] = useState<Record<string, boolean>>({});
  const isFolded = (f: DiffFile) => (folded ? folded.has(f.path) : (own[f.path] ?? foldReason(f) !== null));
  return (
    <div className={["diff-view", className].filter(Boolean).join(" ")} role="group" aria-label={label}>
      {files.map((f) => (
        <FileSection
          key={f.path}
          {...props}
          file={f}
          isFolded={isFolded(f)}
          onToggle={() => {
            const next = !isFolded(f);
            if (!folded) setOwn((o) => ({ ...o, [f.path]: next }));
            onFoldedChange?.(f.path, next);
          }}
        />
      ))}
    </div>
  );
}
