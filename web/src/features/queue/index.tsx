import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { isApiError, useActiveRuns, useCan, useConfigObjects, useMoveRun, usePauseQueue, useQueue, useQuotas, useReleaseRun, useResetQuota, useResumeQueue } from "@/api";
import type { AgentRef, Quota, QueueEntry } from "@/api";
import { Page } from "@/app/Page";
import { PlainName } from "@/features/matrix/PlainName";
import { QueryGate } from "@/app/LoadProblem";
import { Banner, Button, Dialog, Icon, IconButton, Isolate, Select, TextField, capitalize, useSnackbar } from "@/ui";
import { agentLabel, quotaAfter, quotaGroup, quotaWords, sameNamespace, priorityToMoveDown, priorityToMoveUp, sentence, when } from "./model";
import "../matrix/rows.css";
import "./queue.css";

const ref = (a: AgentRef): string => `${a.namespace}/${a.name}`;

export default function QueuePage() {
  const q = useQueue();
  const active = useActiveRuns();
  const quotas = useQuotas();
  const canAudit = useCan("audit_list");
  const hideNs = sameNamespace([...(active.data ?? []).map((r) => r.agent), ...(q.data?.waiting ?? []).map((w) => w.agent), ...(q.data?.pausedAgents ?? [])]);
  return (
    <Page title="Queue" back={{ to: "/settings", label: "Back to settings" }} subtitle={q.data && active.data ? sentence(q.data, active.data.length) : undefined}>
      {q.data === undefined && (
        <QueryGate query={q} what="The queue did not load" works="The rest of Settings still works.">
          {() => null}
        </QueryGate>
      )}
      {q.data && (
        <div className="queue">
          <PauseBar state={q.data} hideNs={hideNs} />
          <section aria-label="Running now" className="queue__section">
            <h2 className="type-title-medium">Running now ({active.data?.length ?? 0})</h2>
            {active.isError && <p className="type-body-medium">Could not load the running runs. {active.error.message}</p>}
            {active.data?.length === 0 && <p className="type-body-medium queue__empty">Nothing runs.</p>}
            {active.data && active.data.length > 0 && (
              <div className="tonal-rows">
                {active.data.map((r) => (
                  <div key={r.id} className="tonal-row queue__row">
                    <span className="queue__lead"><Icon name="play_arrow" size="medium" /></span>
                    <div className="queue__what">
                      <p className="type-body-large">
                        <PlainName>{r.title}</PlainName>
                      </p>
                      <p className="type-body-small queue__line">
                        {agentLabel(r.agent, hideNs)}
                        {r.startedAt ? `, started ${when(r.startedAt)}` : ""}
                      </p>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </section>
          <Waiting entries={q.data.waiting} hideNs={hideNs} />
          <Limits slots={q.data.slots} quotas={quotas.data} hideNs={hideNs} error={quotas.isError ? quotas.error.message : undefined} />
          {canAudit && (
            <p className="type-body-medium">
              <Link to="/activity">See who did what in the activity log</Link>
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
  const canRelease = useCan("run_release");
  const move = useMoveRun();
  const release = useReleaseRun();
  const snackbar = useSnackbar();
  const fail = (e: Error) => snackbar.show({ message: isApiError(e) ? e.message : "The server did not answer." });
  return (
    <section aria-label="Waiting" className="queue__section">
      <h2 className="type-title-medium">Waiting ({entries.length})</h2>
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
                  <p className="type-body-large">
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
                  {canRelease && e.waitReason?.code === "stop_not_confirmed" && (
                    <Button variant="tonal" size="medium" disabled={release.isPending} onClick={() => release.mutate(e.runId, { onSuccess: () => snackbar.show({ message: "Released" }), onError: fail })}>
                      Release
                    </Button>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}

function Limits({ slots, quotas, hideNs, error }: { hideNs: boolean; slots: { name: string; namespace: string; slotsTotal: number; slotsUsed: number; note?: string }[]; quotas: Quota[] | undefined; error?: string }) {
  const canReset = useCan("quota_reset");
  const reset = useResetQuota();
  const snackbar = useSnackbar();
  const [asking, setAsking] = useState<Quota | null>(null);
  return (
    <section aria-label="Limits" className="queue__section">
      <h2 className="type-title-medium">Limits</h2>
      <div className="tonal-rows">
        {slots.map((s) => (
          <p key={`${s.namespace}/${s.name}`} className="tonal-row type-body-medium queue__slots">
            Worker pool {s.name}: {s.slotsUsed} of {s.slotsTotal} slots in use.{s.note ? <> <Isolate>{capitalize(s.note)}{/[.!?]$/.test(s.note) ? "" : "."}</Isolate></> : null}
          </p>
        ))}
      {error && <p className="type-body-medium">Could not load the quotas. {error}</p>}
      {quotas?.length === 0 && <p className="type-body-medium queue__empty">No quota is set.</p>}
      {quotas?.map((q) => (
        <div key={q.key} className="tonal-row queue__quota">
          <p className="type-body-medium queue__quota-text">
            {q.agent ? agentLabel(q.agent, hideNs) : q.key}{quotaGroup(q) ? ` for ${quotaGroup(q)}` : ""}: {quotaWords(q)}{quotaAfter(q)}
          </p>
          {canReset && (
            <Button variant="tonal" size="medium" onClick={() => setAsking(q)}>
              Reset
            </Button>
          )}
        </div>
      ))}
      </div>
      {asking && (
        <Dialog
          open
          alert
          onClose={() => setAsking(null)}
          title={`Reset ${asking.agent ? ref(asking.agent) : asking.key}?`}
          actions={
            <>
              <Button variant="text" onClick={() => setAsking(null)}>
                Cancel
              </Button>
              <Button
                variant="text"
                disabled={reset.isPending}
                onClick={() => reset.mutate(asking.key, { onSuccess: () => { setAsking(null); snackbar.show({ message: "Quota reset" }); }, onError: (e) => snackbar.show({ message: e.message }) })}
              >
                Reset
              </Button>
            </>
          }
        >
          <p className="type-body-medium">The count goes back to zero now, so runs that wait for it can start.</p>
        </Dialog>
      )}
    </section>
  );
}
