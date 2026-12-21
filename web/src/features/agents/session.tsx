import { useLocation, useNavigate, useParams } from "@tanstack/react-router";
import { useMemo, useRef, useState } from "react";
import type { Session } from "@/api";
import { isApiError, isRunId, runningChildrenOf, useCan, useChangeSet, useDashboard, useSessionChanges, useRecoverSession, useRetryRun, useSession, useSessionStream, useSessions, useStopSession, useTranscript } from "@/api";
import { PaneHeader } from "@/app/PaneHeader";
import { useHideNavBar, usePageTitle } from "@/app/shellContext";
import { useBreakpoint } from "@/app/breakpoints";
import { Button, Checkbox, Dialog, IconButton, Skeleton, StateShape, Tabs, Tooltip, useSnackbar } from "@/ui";
import { OFFLINE_REASON, useOnline } from "./Connection";
import { Composer } from "./Composer";
import { DecisionBlock } from "./DecisionBlock";
import { StateMessage, describeError } from "./StateMessage";
import { TranscriptView } from "./TranscriptView";
import { age, ago, plural, shapeState, startedByText, stateWord } from "./lib/format";
import { useNow } from "./lib/now";
import { buildRows, pendingDecision } from "./lib/transcript";
import type { ForgeAttention } from "./lib/transcript";
import { useDelayed } from "./lib/useDelayed";
import { useElementWidth, useKeyboardInset } from "./lib/useViewport";
import { SessionMenu } from "./SessionMenu";
import { DetailsPanel } from "./SessionDetails";
import { ChangesPanel } from "./SessionChanges";
import "./session.css";

/** From this pane width the Changes tab stands beside the Activity. */
export const SIDE_BY_SIDE_PX = 1100;

function stateLine(s: Session, unknown: boolean, now: number): string {
  if (unknown) return "State not known: no connection";
  switch (s.state) {
    case "needs_you": {
      const why = { approve_push: "approve push", approve_tool: "approve a tool call", answer_question: "answer a question" }[String(s.waitingFor)];
      return `Waiting for you${why ? `: ${why}` : ""}`;
    }
    case "working":
      return `Now: ${s.liveLine ?? "working"}`;
    case "queued":
      return s.queuePosition ? `Number ${s.queuePosition} in the queue${s.liveLine && s.liveLine !== "Waiting in the queue" ? `: ${s.liveLine}` : ""}` : "Waiting in queue";
    case "failed":
      return s.failure?.message ?? "Failed";
    default:
      return `${stateWord(s.state)}, ${ago(s.updatedAt, now)}`;
  }
}

function SessionBody({ session, gone }: { session: Session; gone: boolean }) {
  const id = session.id;
  const rootRef = useRef<HTMLDivElement>(null);
  const hash = useLocation({ select: (l) => l.hash });
  const online = useOnline();
  const now = useNow();
  const snackbar = useSnackbar();
  const transcript = useTranscript(id);
  const changes = useChangeSet(id);
  const pendingChanges = useSessionChanges(isRunId(id) ? undefined : id).data ?? [];
  const all = useSessions();
  const stop = useStopSession(id);
  const recover = useRecoverSession(id);
  const retry = useRetryRun();
  const canInterrupt = useCan(isRunId(id) ? "run_cancel" : "session_interrupt");
  const canRecover = useCan("session_recover") && !gone && !isRunId(id) && session.state === "failed";
  const canRetry = useCan("run_retry") && !gone && session.runId !== null && ["failed", "stopped"].includes(session.state) && isRunId(id);
  const running = runningChildrenOf(all.data ?? [], id);
  const [withChildren, setWithChildren] = useState(true);
  useSessionStream(isRunId(id) ? undefined : id, gone);
  const [tab, setTab] = useState<"activity" | "changes" | "details">("activity");
  const [stopping, setStopping] = useState(false);
  const [focusSignal, setFocusSignal] = useState(0);
  const navigate = useNavigate();
  const compact = useBreakpoint() === "compact";
  const width = useElementWidth(rootRef);
  useKeyboardInset(rootRef);
  useHideNavBar();
  usePageTitle(`${stateWord(session.state)}: ${session.title}`);

  const wide = width >= SIDE_BY_SIDE_PX;
  const active = wide && tab === "changes" ? "activity" : tab;
  const subagentNames = useMemo(() => new Map(session.subagents.map((h) => [h.id, h.name])), [session.subagents]);
  const rows = useMemo(() => buildRows(transcript.items), [transcript.items]);
  const byId = useMemo(() => new Map((all.data ?? []).map((s) => [s.id, s])), [all.data]);
  const cs = changes.data ?? null;
  const attention = useDashboard().data?.attention;
  const forge = attention?.find((a): a is ForgeAttention => a.kind === "approve_forge" && a.sessionId === id) ?? null;
  const pending = pendingDecision(session, transcript.items, cs, forge);
  const lastError = [...rows].reverse().find((r) => r.kind === "error");
  const focusRowId = hash === "error" && lastError ? lastError.id : null;
  const changeCount = cs?.files.length ?? 0;
  const canStop = !gone && canInterrupt && ["working", "queued", "needs_you"].includes(session.state);

  const tabs = [
    { value: "activity", label: "Activity" },
    ...(wide ? [] : [{ value: "changes", label: changeCount ? `Changes ${changeCount}` : "Changes" }]),
    { value: "details", label: "Details" },
  ];

  const activity = (
    <>
      {transcript.isLoading ? (
        <div className="session__loading" aria-busy="true">
          <p className="type-body-medium">Loading the activity</p>
        </div>
      ) : transcript.error && transcript.items.length === 0 ? (
        <StateMessage title="The activity could not be loaded" role="alert" action={{ label: "Try again", onClick: transcript.refetch }} details={describeError(transcript.error).details}>
          {describeError(transcript.error).message}
        </StateMessage>
      ) : (
        <TranscriptView
          key={id}
          rows={rows}
          agent={session.agent}
          sessions={byId}
          now={now}
          unknown={!online}
          subagents={subagentNames}
          hasOlder={transcript.hasOlder}
          loadingOlder={transcript.loadingOlder}
          loadOlder={transcript.loadOlder}
          focusRowId={focusRowId}
        />
      )}
      <div className="session__bottom" data-snackbar-dock="">
        {pending && <DecisionBlock pending={pending} session={session} autoFocus={hash === "decision"} onDone={() => setFocusSignal((n) => n + 1)} />}
        <Composer
          key={id}
          session={session}
          focusSignal={focusSignal}
          gone={gone}
          question={pending?.kind === "question" && pending.item.questions.length === 1 ? pending.item : null}
          onAnswered={() => setFocusSignal((n) => n + 1)}
        />
      </div>
    </>
  );

  const primary = (
    canStop ? (
      compact ? (
        <Tooltip text="Stop">
          <IconButton icon="stop" label="Stop" variant="tonal" disabled={!online} disabledInteractive={!online} aria-describedby={online ? undefined : "session-offline-why"} onClick={() => online && setStopping(true)} />
        </Tooltip>
      ) : (
        <Button variant="tonal" icon="stop" disabled={!online} disabledInteractive={!online} aria-describedby={online ? undefined : "session-offline-why"} onClick={() => online && setStopping(true)}>
          Stop
        </Button>
      )
    ) : canRecover ? (
      <Button variant="tonal" icon="refresh" disabled={!online || recover.isPending} disabledInteractive={!online} onClick={() => online && recover.mutate()}>
        Recover
      </Button>
    ) : gone ? (
      <Button variant="tonal" onClick={() => void navigate({ to: "/agents" })}>
        All agents
      </Button>
    ) : canRetry ? (
      <Button variant="tonal" icon="refresh" disabled={!online || retry.isPending} disabledInteractive={!online} onClick={() => online && session.runId && retry.mutate(session.runId)}>
        Try again
      </Button>
    ) : undefined
  );

  const subtitle = `${session.agent}, started by ${startedByText(session.startedBy)}, ${age(session.createdAt, now)}`;

  return (
    <div className="session" ref={rootRef} data-wide={wide ? "" : undefined}>
      <PaneHeader
        title={session.title}
        subtitle={subtitle}
        actions={
          <>
            {primary}
            {!isRunId(id) && <SessionMenu session={session} />}
          </>
        }
      />
      {!online && (
        <span id="session-offline-why" className="visually-hidden">
          {OFFLINE_REASON}
        </span>
      )}
      <p className="type-body-medium session__state" data-testid="session-state">
        <StateShape state={shapeState(online ? session.state : "unknown")} size={20} decorative />
        <span>{gone ? "This agent no longer exists. You can still read what it did." : stateLine(session, !online, now)}</span>
      </p>

      <Tabs label="Parts of this agent" tabs={tabs} value={active} onChange={(v) => setTab(v as typeof tab)} />

      <div className="session__panels">
        <section id="panel-activity" role="tabpanel" aria-labelledby="tab-activity" className="session__panel session__panel--activity" hidden={active !== "activity"}>
          {activity}
        </section>
        {wide && (
          <aside className="session__side" aria-label="Changes">
            <ChangesPanel session={session} changeSet={cs} pending={pendingChanges} error={changes.error} onRetry={() => void changes.refetch()} heading />
          </aside>
        )}
        {!wide && (
          <section id="panel-changes" role="tabpanel" aria-labelledby="tab-changes" className="session__panel session__panel--scroll" hidden={active !== "changes"}>
            {active === "changes" && <ChangesPanel session={session} changeSet={cs} pending={pendingChanges} error={changes.error} onRetry={() => void changes.refetch()} />}
          </section>
        )}
        <section id="panel-details" role="tabpanel" aria-labelledby="tab-details" className="session__panel session__panel--scroll" hidden={active !== "details"}>
          {active === "details" && <DetailsPanel session={session} now={now} />}
        </section>
      </div>

      <Dialog
        open={stopping}
        alert
        onClose={() => setStopping(false)}
        title="Stop this agent?"
        actions={
          <>
            <Button variant="text" onClick={() => setStopping(false)}>
              Keep running
            </Button>
            <Button
              variant="filled"
              disabled={stop.isPending}
              onClick={() =>
                stop.mutate({ includeChildren: running > 0 && withChildren }, {
                  onSuccess: (r) => {
                    setStopping(false);
                    snackbar.show({ message: r.stoppedChildren > 0 ? `Stopped. ${plural(r.stoppedChildren, "child", "children")} stopped too` : "Stopped" });
                  },
                })
              }
            >
              Stop
            </Button>
          </>
        }
      >
        <p className="type-body-medium">
          {running > 0
            ? `This ends the run. A new message continues the session. ${plural(running, "child", "children")} ${running === 1 ? "is" : "are"} still running.`
            : "This ends the run. A new message continues the session. It has no running children."}
        </p>
        {running > 0 && <Checkbox checked={withChildren} onChange={setWithChildren} label={`Stop the ${plural(running, "running child", "running children")} too`} />}
        {stop.isError && (
          <p className="type-body-medium" role="alert">
            {stop.error.message}
          </p>
        )}
      </Dialog>
    </div>
  );
}

export default function SessionDetail() {
  const { sessionId } = useParams({ strict: false });
  const q = useSession(sessionId);
  const slow = useDelayed(q.isLoading);
  const navigate = useNavigate();
  useHideNavBar();

  if (q.data) return <SessionBody key={q.data.id} session={q.data} gone={q.isError && isApiError(q.error) && q.error.code === "not_found"} />;
  if (q.isError) {
    const missing = isApiError(q.error) && q.error.code === "not_found";
    const e = describeError(q.error);
    return (
      <div className="session session--message">
        <PaneHeader title="Agent" />
        <StateMessage
          title={missing ? "This agent does not exist" : "The agent could not be loaded"}
          role="alert"
          action={missing ? { label: "Back to the list", onClick: () => void navigate({ to: "/agents" }) } : { label: "Try again", onClick: () => void q.refetch() }}
          details={e.details}
        >
          {missing ? "It may have been archived, or the address is old." : e.message}
        </StateMessage>
      </div>
    );
  }
  return (
    <div className="session session--message" aria-busy="true">
      <PaneHeader title="Agent" />
      {slow && (
        <div className="session__skeleton" aria-hidden="true">
          <Skeleton className="session__skeleton-line" />
          <Skeleton className="session__skeleton-line" />
        </div>
      )}
    </div>
  );
}
