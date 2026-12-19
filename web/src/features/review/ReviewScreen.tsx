import { useNavigate } from "@tanstack/react-router";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import {
  isApiError,
  keys,
  useAddReviewComment,
  useApproveChangeSet,
  useCan,
  useChange,
  useMe,
  useSessionChanges,
  sameRef,
  useConnection,
  useConsole,
  useDashboard,
  useDecideForge,
  useRemoveReviewComment,
  useReview,
  useSendBackChangeSet,
  useSetFileViewed,
} from "@/api";
import type { ChangeSet, ForgeApproval, Review } from "@/api";
import { forgeLabel } from "@/features/dashboard/model";
import { FORGE_LINE_COMMENTS, approveLabel, forgeOffReason, forgeStateSentence, forgeTarget, rejectLabel } from "@/features/forge/model";
import { PaneContext } from "@/app/PaneHeader";
import { PaneHeader } from "@/app/PaneHeader";
import { atLeast, useBreakpoint } from "@/app/breakpoints";
import { isTypingTarget } from "@/app/keyboard";
import { Button, Checkbox, Dialog, IconButton, Isolate, useSnackbar } from "@/ui";
import { DisplayOptions } from "./DisplayOptions";
import { DiffView, fileAnchor, lfsWords, parsePatch, refKey } from "./diff";
import type { DiffComment, DiffFile, LineRef } from "./diff";
import { findChange } from "./diff/patch";
import { ApproveBar, ChangeFacts } from "./ApproveBar";
import { Composer } from "./Composer";
import { FileTree, orderLikeTree } from "./FileTree";
import { SendBackSheet } from "./SendBackSheet";
import { Sheet } from "./Sheet";
import { Shortcuts } from "./Shortcuts";
import {
  acknowledgeLabel,
  lostHeadline,
  lostLabel,
  needsLostTick,
  decidedSentence,
  isFolded,
  newCommits,
  nextAfter,
  nextDecision,
  plural,
  progressText,
  sameRead,
  targetWords,
  toDiffComment,
  toDiffFile,
  toNewComment,
  viewedPaths,
} from "./model";
import { useReviewPrefs } from "./prefs";
import { springScrollTo, useWidth } from "./viewport";
import "./review.css";

/** The pane must be this wide before split view is offered. */
const SPLIT_MIN_PANE = 840;

function leave(navigate: ReturnType<typeof useNavigate>, sessionId: string | null) {
  const idx = (window.history.state as { __TSR_index?: number } | null)?.__TSR_index;
  if (typeof idx === "number" && idx > 0) window.history.back();
  else if (sessionId) void navigate({ to: "/agents/$sessionId", params: { sessionId } });
  else void navigate({ to: "/" });
}

function fileOfFocus(): string | null {
  const el = document.activeElement;
  return el instanceof HTMLElement ? (el.closest<HTMLElement>("section.diff-file")?.dataset.path ?? null) : null;
}

/** The review of a held pull request call: the same screen, decided through the approval of the call, with its head above the files. */
export interface ForgeReview {
  approval: ForgeApproval;
  top: ReactNode;
}

export function ReviewScreen({ sessionId, initial, forge }: { sessionId: string | null; initial: ChangeSet; forge?: ForgeReview }) {
  const { api, queryClient: qc } = useConsole();
  const navigate = useNavigate();
  const bp = useBreakpoint();
  const wide = atLeast(bp, "expanded");
  const snackbar = useSnackbar();
  const connection = useConnection();
  const dashboard = useDashboard();

  // A change never moves: a new push is a new change and the shown one is superseded. What is shown stays until the person asks.
  const [shown, setShown] = useState<ChangeSet>(initial);
  const shownLive = useChange(shown.id).data ?? shown;
  const pending = useSessionChanges(forge ? undefined : (sessionId ?? undefined)).data ?? [];
  const call = forge?.approval ?? null;
  const approveOffReason = call ? forgeOffReason(call, shown.headSha) : null;
  const me = useMe();
  const reviewQuery = useReview(shown.id);
  const review = reviewQuery.data;

  const [override, setOverride] = useState<Record<string, boolean>>({});
  const [prefs, setPrefs] = useReviewPrefs();
  const [compose, setCompose] = useState<{ target: LineRef; editing: DiffComment | null } | null>(null);
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const draft = drafts[shown.id] ?? "";
  const setDraft = useCallback((v: string) => setDrafts((d) => ({ ...d, [shown.id]: v })), [shown.id]);
  const [composeError, setComposeError] = useState<string | null>(null);
  const [sendBackOpen, setSendBackOpen] = useState(false);
  const [sendBackError, setSendBackError] = useState<string | null>(null);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [keysOpen, setKeysOpen] = useState(false);
  const [displayOpen, setDisplayOpen] = useState(false);
  const [barError, setBarError] = useState<string | null>(null);
  const [status, setStatus] = useState("");
  const [current, setCurrent] = useState<string | null>(orderLikeTree(initial.files)[0]?.path ?? null);
  const [scrolled, setScrolled] = useState(false);
  const [now] = useState(Date.now);
  const [commitsOpen, setCommitsOpen] = useState(false);

  const scrollRef = useRef<HTMLDivElement>(null);
  const rootRef = useRef<HTMLDivElement>(null);
  const pendingScroll = useRef<string | null>(null);
  /** The file a jump went to stays the current one while it is on screen, even when the end of the page stops it short of the top. */
  const lock = useRef<string | null>(null);
  const width = useWidth(scrollRef);
  const canSplit = width >= SPLIT_MIN_PANE;
  const mode = canSplit && prefs.mode === "split" ? "split" : "unified";

  const setViewed = useSetFileViewed(shown.id);
  const addComment = useAddReviewComment(shown.id);
  const removeComment = useRemoveReviewComment(shown.id);
  const approve = useApproveChangeSet(shown.id);
  const sendBack = useSendBackChangeSet(shown.id);
  const decideForge = useDecideForge(call?.id ?? "");

  // ----- state of the decision -----
  const canDecide = useCan("approval_decide");
  const canComment = useCan("change_comment_add") && (!call || FORGE_LINE_COMMENTS);
  const canUncomment = useCan("change_comment_delete");
  const canView = useCan("change_viewed_set");
  const deciding = approve.isPending || sendBack.isPending || decideForge.isPending;
  // One session can wait with a change per branch: only the same repository and branch is a newer version
  const newer = pending.find((c) => c.id !== shown.id && sameRef(c, shown)) ?? null;
  const stale = !call && (shownLive.state === "superseded" || newer !== null);
  const newCount = newer ? newCommits(shown, newer) : stale ? 1 : 0;
  const decided = (call ? call.state !== "pending" : shownLive.state !== "pending") && !stale && !deciding;
  const offline = connection.state !== "live";
  const [ackedChange, setAckedChange] = useState<string | null>(null);
  const [lostAckedChange, setLostAckedChange] = useState<string | null>(null);
  const needLost = needsLostTick(shown);
  const lostAcknowledged = !needLost || lostAckedChange === shown.id;
  const hiddenCount = shown.hidden.count;
  // The tick belongs to the head it was given for: a new head asks again.
  const acknowledged = (hiddenCount === 0 || ackedChange === shown.id) && lostAcknowledged;

  const viewed = useMemo(() => viewedPaths(review, shown.headSha), [review, shown.headSha]);
  const ordered = useMemo(() => orderLikeTree(shown.files), [shown.files]);
  const files: DiffFile[] = useMemo(() => ordered.map((f) => toDiffFile(f, shown.headSha)), [ordered, shown.headSha]);
  const folded = useMemo(() => new Set(shown.files.filter((f) => isFolded(f, viewed, override)).map((f) => f.path)), [shown.files, viewed, override]);
  const comments: DiffComment[] = useMemo(() => (review?.comments ?? []).map(toDiffComment), [review]);
  const commentsByFile = useMemo(() => {
    const m = new Map<string, number>();
    for (const c of comments) m.set(c.path, (m.get(c.path) ?? 0) + 1);
    return m;
  }, [comments]);
  const viewedCount = shown.files.filter((f) => viewed.has(f.path)).length;
  const unviewed = shown.files.length - viewedCount;

  // ----- data access for the diff -----
  const loadDiff = useCallback(
    (file: DiffFile) =>
      qc
        .fetchQuery({ queryKey: keys.filePatch(shown.id, file.path), queryFn: () => api.getFilePatch(shown.id, file.path), staleTime: Infinity })
        .then((p) => p.diff),
    [qc, api, shown.id],
  );
  const loadSource = useCallback(
    (file: DiffFile) =>
      qc
        .fetchQuery({ queryKey: keys.fileText(shown.id, "old", file.path), queryFn: () => api.getFileText(shown.id, file.path, "old"), staleTime: Infinity })
        .then((t) => ({ text: t.text, cut: t.binary ? ("binary" as const) : t.truncated ? ("truncated" as const) : null })),
    [qc, api, shown.id],
  );

  const quoteOf = useCallback(
    (t: LineRef): string[] => {
      const p = qc.getQueryData<{ diff: string | null }>(keys.filePatch(shown.id, t.path));
      if (!p?.diff) return [];
      const hunks = parsePatch(p.diff);
      const out: string[] = [];
      const c = findChange(hunks, t.side, t.line);
      if (c) out.push(c.content);
      return out;
    },
    [qc, shown.id],
  );

  // ----- scrolling -----
  const scrollToFile = useCallback((path: string) => {
    const sc = scrollRef.current;
    const el = document.getElementById(fileAnchor(path));
    if (!sc || !el) return;
    setCurrent(path);
    lock.current = path;
    void springScrollTo(sc, () => sc.scrollTop + el.getBoundingClientRect().top - sc.getBoundingClientRect().top);
  }, []);

  const trackCurrent = useCallback(() => {
    const sc = scrollRef.current;
    if (!sc) return;
    const box = sc.getBoundingClientRect();
    if (lock.current) {
      const r = document.getElementById(fileAnchor(lock.current))?.getBoundingClientRect();
      if (r && r.top < box.bottom && r.bottom > box.top) {
        setScrolled(sc.scrollTop > 0);
        return;
      }
      lock.current = null;
    }
    const edge = box.top + 2;
    let found: string | null = null;
    for (const s of sc.querySelectorAll<HTMLElement>("section.diff-file")) {
      if (s.getBoundingClientRect().top <= edge) found = s.dataset.path ?? found;
      else break;
    }
    if (found) setCurrent((c) => (c === found ? c : found));
    setScrolled(sc.scrollTop > 0);
  }, []);

  useEffect(() => {
    const sc = scrollRef.current;
    if (!sc) return;
    let raf = 0;
    const onScroll = () => {
      cancelAnimationFrame(raf);
      raf = requestAnimationFrame(trackCurrent);
    };
    sc.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      sc.removeEventListener("scroll", onScroll);
      cancelAnimationFrame(raf);
    };
  }, [trackCurrent]);

  // After a file is marked viewed it folds; then the next one is brought to the top.
  useEffect(() => {
    const p = pendingScroll.current;
    if (!p) return;
    pendingScroll.current = null;
    requestAnimationFrame(() => scrollToFile(p));
  }, [viewed, scrollToFile]);

  // ----- viewed -----
  const toggleViewed = useCallback(
    (path: string, value: boolean) => {
      const name = path.split("/").pop() ?? path;
      setOverride((o) => Object.fromEntries(Object.entries(o).filter(([k]) => k !== path)));
      if (value) {
        void loadDiff({ path } as DiffFile).catch(() => undefined);
        const next = nextAfter(ordered, path);
        if (next) {
          pendingScroll.current = next;
          // The next file is the current one from this keypress on, not from the frame that starts the scroll:
          // a second "v" a moment later must act on it, whatever the load.
          setCurrent(next);
          lock.current = next;
        }
      }
      setViewed.mutate(
        { path, headSha: shown.headSha, viewed: value },
        { onError: () => snackbar.show({ message: "Could not save that. Try again." }) },
      );
      const count = viewedCount + (value ? 1 : -1);
      setStatus(`${name} ${value ? "viewed" : "not viewed"}. ${progressText(count, shown.files.length)}.`);
    },
    [loadDiff, ordered, shown.files.length, shown.headSha, setViewed, snackbar, viewedCount],
  );

  // ----- comments -----
  const openComposer = useCallback(
    (t: LineRef, editing: DiffComment | null = null) => {
      setCompose({ target: t, editing });
      if (editing) setDraft(editing.body);
      setComposeError(null);
    },
    [setDraft],
  );

  const closeComposer = useCallback(() => {
    const t = compose?.target;
    setCompose(null);
    setDraft("");
    setComposeError(null);
    if (t) {
      requestAnimationFrame(() => {
        for (const b of document.querySelectorAll<HTMLElement>("[data-line-ref]")) {
          if (b.dataset.lineRef === refKey(t)) {
            b.focus({ preventScroll: true });
            return;
          }
        }
      });
    }
  }, [compose, setDraft]);

  // The line being commented stays above the sheet.
  useEffect(() => {
    if (!compose || wide) return;
    const t = compose.target;
    requestAnimationFrame(() => {
      for (const b of document.querySelectorAll<HTMLElement>("[data-line-ref]")) {
        if (b.dataset.lineRef === refKey(t)) {
          b.scrollIntoView({ block: "nearest" });
          return;
        }
      }
    });
  }, [compose, wide]);

  const saveComment = useCallback(() => {
    if (!compose) return;
    const { target, editing } = compose;
    const body = draft.trim();
    if (!body) return;
    setComposeError(null);
    addComment.mutate(
      { path: target.path, side: target.side, line: target.line, body, headSha: shown.headSha },
      {
        onSuccess: () => {
          if (editing) removeComment.mutate(editing.id);
          setStatus(editing ? "Comment saved." : "Comment added.");
          closeComposer();
        },
        onError: (e) =>
          setComposeError(isApiError(e) && e.code === "conflict" ? "The agent added commits. Show the new version first. Your text is kept." : "Could not save the comment. Your text is kept. Try again."),
      },
    );
  }, [compose, draft, addComment, removeComment, shown.headSha, closeComposer]);

  const deleteComment = useCallback(
    (c: DiffComment) => {
      removeComment.mutate(c.id, { onSuccess: () => setStatus("Comment deleted.") });
    },
    [removeComment],
  );

  // ----- decisions -----
  const finish = useCallback(
    (message: string) => {
      const next = nextDecision(dashboard.data?.attention ?? [], sessionId ?? "");
      snackbar.show({
        message,
        action: next ? { label: next.label, onClick: () => void navigate({ to: next.to, params: next.params as never }) } : undefined,
      });
      if (!call) leave(navigate, sessionId);
    },
    [dashboard.data, navigate, sessionId, snackbar, call],
  );

  const doApprove = useCallback(() => {
    setConfirmOpen(false);
    if (stale || offline || deciding || !acknowledged || approveOffReason !== null) return;
    setBarError(null);
    const failed = (e: unknown) => {
      if (isApiError(e) && e.code === "conflict") return;
      setBarError(isApiError(e) ? `Could not approve: ${e.message}` : "Could not approve. Try again.");
    };
    if (call) {
      decideForge.mutate({ approve: true, ...(call.headSha ? { expectedHead: call.headSha } : {}), ...(hiddenCount > 0 ? { acknowledgeHidden: true } : {}) }, { onSuccess: () => finish("Approved"), onError: failed });
      return;
    }
    approve.mutate(
      { headSha: shown.headSha, version: shown.version, ...(hiddenCount > 0 ? { acknowledgeHidden: true } : {}), ...(needLost ? { acknowledgeLost: true } : {}) },
      {
        onSuccess: () => finish("Approved and pushed"),
        onError: (e) => {
          if (isApiError(e) && e.code === "conflict") return;
          setBarError(isApiError(e) ? `Could not push: ${e.message}` : "Could not push. Try again.");
        },
      },
    );
  }, [approve, decideForge, call, shown, finish, stale, offline, deciding, acknowledged, hiddenCount, needLost, approveOffReason]);

  const onApprove = () => {
    if (unviewed > 0 || shown.force) setConfirmOpen(true);
    else doApprove();
  };

  // The question about unviewed files must not outlive the reason to ask it.
  if ((stale || offline) && confirmOpen) setConfirmOpen(false);

  const doSendBack = useCallback(
    (note: string) => {
      setSendBackError(null);
      if (call) {
        decideForge.mutate(
          { approve: false, ...(note ? { comment: note } : comments.length > 0 ? { comment: "Please look at the comments on the lines." } : {}) },
          {
            onSuccess: () => {
              setSendBackOpen(false);
              finish("Rejected");
            },
            onError: (e) => {
              if (isApiError(e) && e.code === "conflict") return setSendBackOpen(false);
              setSendBackError("Could not reject it. Your comments are kept. Try again.");
            },
          },
        );
        return;
      }
      sendBack.mutate(
        { headSha: shown.headSha, version: shown.version, note: note || "Please look at the comments on the lines." },
        {
          onSuccess: () => {
            setSendBackOpen(false);
            finish("Sent back");
          },
          onError: (e) => {
            if (isApiError(e) && e.code === "conflict") {
              setSendBackOpen(false);
              return;
            }
            setSendBackError("Could not send it back. Your comments are kept. Try again.");
          },
        },
      );
    },
    [sendBack, decideForge, call, comments.length, shown, finish],
  );

  const showNewVersion = useCallback(async () => {
    const old = shown;
    const wasViewed = [...viewedPaths(review, old.headSha)];
    let next: ChangeSet | null = newer;
    try {
      next ??= await api.getPendingChange(shownLive);
    } catch {
      next = null;
    }
    if (!next) {
      snackbar.show({ message: "There is no newer version to show yet." });
      return;
    }
    const target = next;
    qc.setQueryData(keys.change(target.id), target);
    setShown(target);
    setOverride({});
    setCompose(null);
    setCurrent(orderLikeTree(target.files)[0]?.path ?? null);
    setStatus(`New version shown. ${plural(target.files.length, "file")}.`);
    // Viewed carries over for a file whose patch is the same under both changes; both reads are by change id, so both are safe.
    const read = (id: string, path: string) => qc.fetchQuery({ queryKey: keys.filePatch(id, path), queryFn: () => api.getFilePatch(id, path), staleTime: Infinity });
    let latest: Review | null = null;
    for (const path of wasViewed) {
      if (!target.files.some((f) => f.path === path)) continue;
      try {
        const [a, b] = await Promise.all([read(old.id, path), read(target.id, path)]);
        if (sameRead(a.diff, b.diff)) latest = await api.setFileViewed(target.id, path, target.headSha, true);
      } catch {
        /* not carried over: the file shows as not viewed */
      }
    }
    if (latest) qc.setQueryData(keys.review(target.id), latest);
  }, [shown, shownLive, newer, review, qc, api, snackbar]);

  // ----- keyboard, while the review is open -----
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || isTypingTarget(e.target)) return;
    const list = ordered;
    const here = fileOfFocus() ?? current ?? list[0]?.path ?? null;
    const idx = list.findIndex((f) => f.path === here);
    const go = (i: number) => {
      const f = list[i];
      if (!f) return;
      scrollToFile(f.path);
      document.getElementById(fileAnchor(f.path))?.querySelector<HTMLElement>(".diff-file__path")?.focus({ preventScroll: true });
    };
    switch (e.key) {
      case "j":
        go(Math.min(list.length - 1, idx + 1));
        break;
      case "k":
        go(Math.max(0, idx - 1));
        break;
      case "v":
        if (here && !decided && canView) toggleViewed(here, !viewed.has(here));
        break;
      case "c": {
        if (decided || !here || !canComment) return;
        const focused = document.activeElement instanceof HTMLElement && document.activeElement.dataset.lineRef ? document.activeElement : null;
        const sec = document.getElementById(fileAnchor(here));
        const btn = focused ?? sec?.querySelector<HTMLElement>("td.diff-gutter-insert .diff-lineno--button, td.diff-gutter-delete .diff-lineno--button") ?? sec?.querySelector<HTMLElement>(".diff-lineno--button");
        if (!btn) return;
        btn.click();
        break;
      }
      case "?":
        setKeysOpen(true);
        break;
      default:
        return;
    }
    e.preventDefault();
  };

  // Shortcuts work wherever focus is on the page, except in a dialog.
  const keyHandler = useRef(onKeyDown);
  useLayoutEffect(() => {
    keyHandler.current = onKeyDown;
  });
  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      // Not while a dialog or sheet has the focus; the app bar (title, back) is part of the review.
      if (e.target instanceof Element && e.target.closest("dialog, [role=dialog], m3e-dialog")) return;
      keyHandler.current(e);
    };
    document.addEventListener("keydown", h);
    return () => document.removeEventListener("keydown", h);
  }, []);

  // ----- pieces -----
  const target = call ? forgeTarget(call) : targetWords(shown);
  const offReason = offline
    ? "No connection. Deciding is off until it is back."
    : !canDecide
      ? "You are not allowed to decide this change."
      : null;
  const busy = approve.isPending || (decideForge.isPending && decideForge.variables?.approve) ? "approve" : sendBack.isPending || decideForge.isPending ? "sendback" : null;
  const backLabel = sessionId ? "Back to the session" : "Back to the dashboard";
  const readOnly = decided || stale;
  const sheetMode = !wide;

  const composerNode =
    compose && wide ? (
      <Composer
        variant="inline"
        heading={compose.target.path.split("/").pop() ?? compose.target.path}
        target={compose.target}
        quote={quoteOf(compose.target)}
        body={draft}
        onBody={setDraft}
        editing={!!compose.editing}
        busy={addComment.isPending}
        error={composeError}
        onSave={saveComment}
        onCancel={closeComposer}
      />
    ) : null;

  const paneInfo = useMemo(
    () => ({ role: "detail" as const, level: "h1" as const, active: true, first: false, scrolled, onBack: () => leave(navigate, sessionId), backLabel }),
    [scrolled, navigate, sessionId, backLabel],
  );

  const menu = <IconButton icon="tune" label="Display options" onClick={() => setDisplayOpen(true)} />;

  return (
    <PaneContext value={paneInfo}>
      <div ref={rootRef} className="review" data-wide={wide ? "" : undefined} data-composing={compose && sheetMode ? "" : undefined}>
        <PaneHeader
          title={call ? forgeLabel(call.action) : "Review changes"}
          subtitle={progressText(viewedCount, shown.files.length)}
          leading={<IconButton icon="arrow_back" label={backLabel} onClick={() => leave(navigate, sessionId)} />}
          actions={menu}
          scrolled={scrolled}
        />
        {wide && (
          <aside className="review__side">
            <FileTree files={ordered.map((f) => ({ path: f.path, viewed: viewed.has(f.path), comments: commentsByFile.get(f.path) ?? 0, note: lfsWords(f.status, f.lfs) ?? undefined }))} current={current} onSelect={scrollToFile} />
          </aside>
        )}
        <div ref={scrollRef} className="review__scroll" tabIndex={-1} onWheel={() => (lock.current = null)} onTouchStart={() => (lock.current = null)}>
          <div className="review__summary">
            {forge ? (
              forge.top
            ) : (
              <>
                <p className="type-label-large review__where">
                  <Isolate>{shown.repository}</Isolate>, branch <Isolate>{shown.branch}</Isolate> into <Isolate>{shown.targetBranch}</Isolate>
                </p>
                <p className="type-title-medium review__title"><Isolate>{shown.title}</Isolate></p>
              </>
            )}
            <p className="type-body-medium review__counts">
              {plural(shown.files.length, "file")}, <span className="review__add">+{shown.additions}</span> <span className="review__del">-{shown.deletions}</span>,{" "}
              <button type="button" className="review__commits-toggle" aria-expanded={commitsOpen} aria-controls="review-commits" onClick={() => setCommitsOpen((v) => !v)}>
                {plural(shown.commits.length, "commit")}
              </button>
            </p>
            <ChangeFacts cs={shown} live={shownLive} />
            <ul id="review-commits" className="review__commits" hidden={!commitsOpen}>
              {shown.commits.map((c) => (
                <li key={c.sha} className="type-body-small">
                  <Isolate>{c.message}</Isolate>
                </li>
              ))}
            </ul>
          </div>
          <DiffView
            files={files}
            mode={mode}
            wrap={prefs.wrap}
            ignoreWhitespace={prefs.whitespace}
            comments={comments}
            readOnly={readOnly}
            onComment={readOnly || !canComment ? undefined : (t) => openComposer(t)}
            onEditComment={readOnly || !canComment || !canUncomment ? undefined : (c) => openComposer({ path: c.path, side: c.side, line: c.line }, c)}
            onDeleteComment={readOnly || !canUncomment ? undefined : deleteComment}
            composer={composerNode && compose ? { target: compose.target, node: composerNode } : null}
            highlight={compose?.target ?? null}
            folded={folded}
            onFoldedChange={(path, f) => setOverride((o) => ({ ...o, [path]: f }))}
            loadDiff={loadDiff}
            loadSource={loadSource}
            label="Changed files"
            fileActions={(f) => (
              <>
                {folded.has(f.path) && (commentsByFile.get(f.path) ?? 0) > 0 && <span className="review__count type-label-medium">{plural(commentsByFile.get(f.path)!, "comment")}</span>}
                {!decided && canView && <Checkbox checked={viewed.has(f.path)} label="Viewed" onChange={(v) => toggleViewed(f.path, v)} />}
              </>
            )}
          />
        </div>
        <div className="review__bar" inert={!!compose && sheetMode}>
          <ApproveBar
            target={target}
            comments={comments.length}
            busy={busy}
            offReason={offReason}
            approveOffReason={approveOffReason}
            stale={stale ? { commits: newCount, onShow: () => void showNewVersion() } : null}
            decided={
              decided
                ? {
                    sentence: call ? (forgeStateSentence(call, now, me.data?.name) ?? "") : decidedSentence(shownLive, now, me.data?.name),
                    onBack: () => (sessionId ? void navigate({ to: "/agents/$sessionId", params: { sessionId } }) : void navigate({ to: "/" })),
                    backLabel,
                  }
                : null
            }
            error={barError}
            hidden={hiddenCount > 0 ? { label: acknowledgeLabel(hiddenCount), acknowledged: ackedChange === shown.id, onAcknowledge: (v) => setAckedChange(v ? shown.id : null) } : null}
            labels={call ? { approve: approveLabel(call), approving: "Approving", reject: rejectLabel } : undefined}
            lost={needLost ? { label: lostLabel(shown), acknowledged: lostAcknowledged, onAcknowledge: (v) => setLostAckedChange(v ? shown.id : null) } : null}
            onApprove={onApprove}
            onSendBack={() => {
              setSendBackError(null);
              setSendBackOpen(true);
            }}
          />
        </div>
        {compose && sheetMode && (
          <Sheet title="Comment" onClose={closeComposer}>
            <Composer
              variant="sheet"
              heading={compose.target.path.split("/").pop() ?? compose.target.path}
              target={compose.target}
              quote={quoteOf(compose.target)}
              body={draft}
              onBody={setDraft}
              editing={!!compose.editing}
              busy={addComment.isPending}
              error={composeError}
              onSave={saveComment}
              onCancel={closeComposer}
            />
          </Sheet>
        )}
        {sendBackOpen && (
          <SendBackSheet
            comments={comments}
            busy={sendBack.isPending}
            error={sendBackError}
            onSend={doSendBack}
            words={call ? { title: "Reject", busy: "Rejecting", noteOptional: true } : undefined}
            onCancel={() => setSendBackOpen(false)}
            onDelete={(id) => removeComment.mutate(id)}
            onEdit={(id, body) => {
              const c = review?.comments.find((x) => x.id === id);
              if (!c) return;
              addComment.mutate({ ...toNewComment(c), body, headSha: shown.headSha }, { onSuccess: () => removeComment.mutate(id) });
            }}
          />
        )}
        <Dialog
          open={confirmOpen}
          onClose={() => setConfirmOpen(false)}
          title={unviewed > 0 ? `${plural(unviewed, "file")} not viewed yet` : call ? "Approve this call" : "This push overwrites the branch"}
          actions={
            <>
              <Button variant="text" onClick={() => setConfirmOpen(false)}>
                Keep reviewing
              </Button>
              <Button variant="filled" disabled={deciding || stale || offline || !acknowledged || approveOffReason !== null} onClick={doApprove}>
                {call ? approveLabel(call) : "Approve and push"}
              </Button>
            </>
          }
        >
          <p className="type-body-medium">{target}.</p>
          {shown.force && <p className="type-body-medium">{lostHeadline(shown)}</p>}
        </Dialog>
        <DisplayOptions open={displayOpen} onClose={() => setDisplayOpen(false)} prefs={prefs} onPrefs={setPrefs} canSplit={canSplit} split={mode === "split"} onShortcuts={() => setKeysOpen(true)} />
        <Shortcuts open={keysOpen} onClose={() => setKeysOpen(false)} />
        <div className="visually-hidden" role="status" aria-live="polite" data-testid="review-status">
          {status}
        </div>
      </div>
    </PaneContext>
  );
}
