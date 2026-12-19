import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { useActiveRuns, useCan, useQueue, useQuotas, useResetQuota } from "@/api";
import type { Quota } from "@/api";
import { Page } from "@/app/Page";
import { QueryGate } from "@/app/LoadProblem";
import { Button, Dialog, Isolate, capitalize, useSnackbar } from "@/ui";
import { agentLabel, quotaAfter, quotaGroup, quotaWords, sameNamespace } from "./model";
import "../matrix/rows.css";
import "./queue.css";

const ref = (a: { namespace: string; name: string }): string => `${a.namespace}/${a.name}`;

export default function QueueSettings() {
  const q = useQueue();
  const active = useActiveRuns();
  const quotas = useQuotas();
  const hideNs = sameNamespace([...(active.data ?? []).map((r) => r.agent), ...(q.data?.waiting ?? []).map((w) => w.agent), ...(q.data?.pausedAgents ?? [])]);
  return (
    <Page title="Queue" subtitle="Limits and quotas of the queue">
      {q.data === undefined && (
        <QueryGate query={q} what="The queue did not load" works="The rest of Settings still works.">
          {() => null}
        </QueryGate>
      )}
      {q.data && (
        <div className="queue">
          <section aria-label="State" className="queue__section">
            <p className="type-body-medium">
              {q.data.paused ? "The whole queue is paused." : "New runs start as soon as there is a slot."} <Link to="/queue">Pause or resume on the Queue page</Link>
            </p>
          </section>
          <Limits slots={q.data.slots} quotas={quotas.data} hideNs={hideNs} error={quotas.isError ? quotas.error.message : undefined} />
          <p className="type-body-medium">
            <Link to="/settings/$kind" params={{ kind: "runpolicies" }}>Edit the run policies that set these limits</Link>
          </p>
        </div>
      )}
    </Page>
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
