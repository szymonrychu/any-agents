import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { ACTIVE_STATES, WAITING_STATES, isApiError, useActiveRuns, useCancelRun, useCan, useClearQueue, useConfigObjects, useFailedRuns, useMoveRun, usePauseQueue, useQueue, useReleaseRun, useResumeQueue, useRetryQueueRun } from "@/api";
import type { AgentRef, QueueEntry, RunLine } from "@/api";
import { Page } from "@/app/Page";
import { PlainName } from "@/features/matrix/PlainName";
import { QueryGate } from "@/app/LoadProblem";
import { Banner, Button, Dialog, Icon, IconButton, Select, TextField, useSnackbar } from "@/ui";
import { actionsFor, agentLabel, stateWords, sameNamespace, priorityToMoveDown, priorityToMoveUp, sentence, when } from "./model";
import "../matrix/rows.css";
import "./queue.css";

const ref = (a: AgentRef): string => `${a.namespace}/${a.name}`;

export default function QueuePage() {
  const q = useQueue();
  const active = useActiveRuns();
  const canAudit = useCan("audit_list");
  const failed = useFailedRuns();
  const hideNs = sameNamespace([...(active.data ?? []).map((r) => r.agent), ...(failed.data ?? []).map((r) => r.agent), ...(q.data?.waiting ?? []).map((w) => w.agent), ...(q.data?.pausedAgents ?? [])]);
  return (
    <Page title="Queue" subtitle={q.data && active.data ? sentence(q.data, active.data.length) : undefined}>
      {q.data === undefined && (
        <QueryGate query={q} what="The queue did not load" works="The rest of Settings still works.">
          {() => null}
        </QueryGate>
      )}
      {q.data && (
        <div className="queue">
          <PauseBar state={q.data} hideNs={hideNs} />
          <section aria-label="Running now" className="queue__section">
            <h2 className="type-title-small">Running now ({active.data?.length ?? 0})</h2>
            <ClearButton what="running" states={ACTIVE_STATES} count={active.data?.length ?? 0} />
            {active.isError && <p className="type-body-medium">Could not load the running runs. {active.error.message}</p>}
            {active.data?.length === 0 && <p className="type-body-medium queue__empty">Nothing runs.</p>}
            {active.data && active.data.length > 0 && (
              <div className="tonal-rows">
                {active.data.map((r) => (
                  <div key={r.id} className="tonal-row queue__row">
                    <span className="queue__lead"><Icon name="play_arrow" size="medium" /></span>
                    <div className="queue__what">
                      <p className="type-body-medium">
                        <PlainName>{r.title}</PlainName>
                      </p>
                      <p className="type-body-small queue__line">
                        {agentLabel(r.agent, hideNs)}, {stateWords(r.state)}
                        {r.startedAt ? `, started ${when(r.startedAt)}` : ""}
                      </p>
                    </div>
                    <div className="queue__buttons">
                      <RunActions run={r} />
                    </div>
                  </div>
                ))}
              </div>
            )}
          </section>
          <Waiting entries={q.data.waiting} hideNs={hideNs} />
          <Failed runs={failed.data} error={failed.isError ? failed.error.message : undefined} hideNs={hideNs} />
          {canAudit && (
            <p className="type-body-medium">
              <Link to="/settings/activity">See who did what in the activity log</Link>
            </p>
          )}
        </div>
      )}
    </Page>
  );
}

function PauseBar({ state, hideNs }: { state: NonNullable<ReturnType<typeof useQueue>["data"]>; hideNs: boolean }) {
  const canPause = useCan("queue_pause");
  const canResume = useCan("queue_resume");
  const pause = usePauseQueue();
  const resume = useResumeQueue();
  const snackbar = useSnackbar();
  const [asking, setAsking] = useState(false);
  const fail = (e: Error) => snackbar.show({ message: e.message });
  return (
    <section aria-label="Pause" className="queue__section">
      {state.paused ? (
        <Banner tone="warning" title="The whole queue is paused" actions={canResume && <Button variant="text" disabled={resume.isPending} onClick={() => resume.mutate({}, { onSuccess: () => snackbar.show({ message: "Resumed" }), onError: fail })}>Resume all</Button>}>
          {state.pauseReason ? `Reason: ${state.pauseReason}` : "No reason was given."} Running work continues; nothing new starts.
        </Banner>
      ) : (
        <p className="type-body-medium">New runs start as soon as there is a slot.</p>
      )}
      {state.pausedAgents.length > 0 && (
        <ul className="queue__paused">
          {state.pausedAgents.map((a) => (
            <li key={ref(a)} className="type-body-medium">
              <span>{agentLabel(a, hideNs)} is paused.</span>
              {canResume && (
                <Button variant="text" size="medium" disabled={resume.isPending} onClick={() => resume.mutate({ agent: a }, { onSuccess: () => snackbar.show({ message: `Resumed ${a.name}` }), onError: fail })}>
                  Resume {a.name}
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      {canPause && (
        <div className="page__actions">
          <Button variant="tonal" size="medium" onClick={() => setAsking(true)}>
            {state.paused ? "Pause one agent too" : "Pause"}
          </Button>
        </div>
      )}
      {asking && (
        <PauseDialog
          busy={pause.isPending}
          allowAll={!state.paused}
          onCancel={() => setAsking(false)}
          onPause={(reason, agent) =>
            pause.mutate({ reason, ...(agent ? { agent } : {}) }, { onSuccess: () => { setAsking(false); snackbar.show({ message: agent ? `Paused ${agent.name}` : "Paused" }); }, onError: fail })
          }
        />
      )}
    </section>
  );
}

function PauseDialog({ busy, allowAll, onCancel, onPause }: { busy: boolean; allowAll: boolean; onCancel: () => void; onPause: (reason: string, agent: AgentRef | undefined) => void }) {
  const agents = useConfigObjects("agents");
  const [reason, setReason] = useState("");
  const [which, setWhich] = useState(allowAll ? "" : "first");
  const options = (agents.data ?? []).map((a) => ({ namespace: a.namespace, name: a.name }));
  const agent = which === "" ? undefined : options.find((o) => ref(o) === which) ?? options[0];
  return (
    <Dialog
      open
      onClose={onCancel}
      title="Pause"
      actions={
        <>
          <Button variant="text" onClick={onCancel}>
            Cancel
          </Button>
          <Button variant="text" disabled={busy || !reason.trim() || (which !== "" && !agent)} onClick={() => onPause(reason.trim(), agent)}>
            Pause
          </Button>
        </>
      }
    >
      <div className="queue__dialog">
        <p className="type-body-medium">Running work continues. Nothing new starts until you resume.</p>
        <Select
          label="What to pause"
          value={which === "first" && options[0] ? ref(options[0]) : which}
          options={[...(allowAll ? [{ value: "", label: "Everything" }] : []), ...options.map((o) => ({ value: ref(o), label: ref(o) }))]}
          onChange={setWhich}
        />
        <TextField label="Why" helper="Kept in the activity log." value={reason} onChange={(e) => setReason(e.target.value)} />
      </div>
    </Dialog>
  );
}

function Waiting({ entries, hideNs }: { entries: QueueEntry[]; hideNs: boolean }) {
  const canMove = useCan("run_move");
  const move = useMoveRun();
  const snackbar = useSnackbar();
  const fail = (e: Error) => snackbar.show({ message: isApiError(e) ? e.message : "The server did not answer." });
  return (
    <section aria-label="Waiting" className="queue__section">
      <h2 className="type-title-small">Waiting ({entries.length})</h2>
      <ClearButton what="waiting" states={WAITING_STATES} count={entries.length} />
      {entries.length === 0 && <p className="type-body-medium queue__empty">Nothing waits.</p>}
      {entries.length > 0 && (
        <div className="tonal-rows">
          {entries.map((e, i) => {
            const up = priorityToMoveUp(entries, i);
            const down = priorityToMoveDown(entries, i);
            return (
              <div key={e.runId} className="tonal-row queue__row">
                <span className="queue__lead type-title-medium">{e.position}</span>
                <div className="queue__what">
                  <p className="type-body-medium">
                    <PlainName>{e.title}</PlainName>
                  </p>
                  <p className="type-body-small queue__line">
                    {agentLabel(e.agent, hideNs)}, waiting since {when(e.queuedAt)}
                  </p>
                  <p className="type-body-medium">{e.waitReason ? e.waitReason.message : i === 0 ? "Next in line." : "Waits for its turn."}</p>
                </div>
                <div className="queue__buttons">
                  {canMove && (
                    <>
                      <IconButton size="medium" icon="expand_less" label={`Move ${e.title} up`} disabled={up === null || move.isPending} onClick={() => up !== null && move.mutate({ id: e.runId, priority: up }, { onError: fail })} />
                      <IconButton size="medium" icon="expand_more" label={`Move ${e.title} down`} disabled={down === null || move.isPending} onClick={() => down !== null && move.mutate({ id: e.runId, priority: down }, { onError: fail })} />
                    </>
                  )}
                  <RunActions run={{ id: e.runId, state: "queued", waitReason: e.waitReason }} />
                </div>
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}

function ClearButton({ what, states, count }: { what: string; states: readonly string[]; count: number }) {
  const canClear = useCan("queue_clear");
  const clear = useClearQueue();
  const snackbar = useSnackbar();
  const [asking, setAsking] = useState(false);
  if (!canClear) return null;
  const done = () => setAsking(false);
  return (
    <>
      <div className="page__actions">
        <Button variant="tonal" size="medium" disabled={count === 0} onClick={() => setAsking(true)}>
          Clear {what}
        </Button>
      </div>
      {asking && (
        <Dialog
          open
          onClose={done}
          title={`Clear ${what} runs`}
          actions={
            <>
              <Button variant="text" onClick={done}>
                Keep them
              </Button>
              <Button
                variant="text"
                disabled={clear.isPending}
                onClick={() =>
                  clear.mutate([...states], {
                    onSuccess: (r) => {
                      done();
                      snackbar.show({ message: `Cancelled ${r.cancelled}${r.cancelRequested ? `, asked ${r.cancelRequested} to stop` : ""}` });
                    },
                    onError: (e) => snackbar.show({ message: isApiError(e) ? e.message : "The server did not answer." }),
                  })
                }
              >
                Clear {count}
              </Button>
            </>
          }
        >
          <p className="type-body-medium">This cancels {count} {count === 1 ? "run" : "runs"}. Work already running is asked to stop.</p>
        </Dialog>
      )}
    </>
  );
}

function RunActions({ run }: { run: { id: string; state: string; waitReason?: { code: string } } }) {
  const canCancel = useCan("run_cancel");
  const canRetry = useCan("run_retry");
  const canRelease = useCan("run_release");
  const cancel = useCancelRun();
  const retry = useRetryQueueRun();
  const release = useReleaseRun();
  const snackbar = useSnackbar();
  const fail = (e: Error) => snackbar.show({ message: isApiError(e) ? e.message : "The server did not answer." });
  const actions = actionsFor(run);
  return (
    <>
      {canCancel && actions.includes("cancel") && (
        <Button variant="tonal" size="medium" disabled={cancel.isPending} onClick={() => cancel.mutate(run.id, { onSuccess: () => snackbar.show({ message: "Cancelled" }), onError: fail })}>
          Cancel
        </Button>
      )}
      {canRetry && actions.includes("retry") && (
        <Button variant="tonal" size="medium" disabled={retry.isPending} onClick={() => retry.mutate(run.id, { onSuccess: () => snackbar.show({ message: "Queued again" }), onError: fail })}>
          Retry
        </Button>
      )}
      {canRelease && actions.includes("release") && (
        <Button variant="tonal" size="medium" disabled={release.isPending} onClick={() => release.mutate(run.id, { onSuccess: () => snackbar.show({ message: "Released" }), onError: fail })}>
          Release
        </Button>
      )}
    </>
  );
}

function Failed({ runs, error, hideNs }: { runs: RunLine[] | undefined; error: string | undefined; hideNs: boolean }) {
  return (
    <section aria-label="Recently failed" className="queue__section">
      <h2 className="type-title-small">Recently failed ({runs?.length ?? 0})</h2>
      {error && <p className="type-body-medium">Could not load the failed runs. {error}</p>}
      {runs?.length === 0 && <p className="type-body-medium queue__empty">Nothing failed.</p>}
      {runs && runs.length > 0 && (
        <div className="tonal-rows">
          {runs.map((r) => (
            <div key={r.id} className="tonal-row queue__row">
              <span className="queue__lead"><Icon name="error" size="medium" /></span>
              <div className="queue__what">
                <p className="type-body-medium">
                  <PlainName>{r.title}</PlainName>
                </p>
                <p className="type-body-small queue__line">
                  {agentLabel(r.agent, hideNs)}, {r.state}
                  {r.startedAt ? `, started ${when(r.startedAt)}` : ""}
                </p>
              </div>
              <div className="queue__buttons">
                <RunActions run={r} />
              </div>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
