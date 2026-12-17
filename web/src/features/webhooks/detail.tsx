import { useQueryClient } from "@tanstack/react-query";
import { useParams } from "@tanstack/react-router";
import { useState } from "react";
import { isApiError, keys, useCan, useDeleteWebhook, useDeliveries, useSetWebhookEnabled, useSpecSchema, usePutWebhook, useWebhook } from "@/api";
import type { Webhook } from "@/api";
import { PaneHeader } from "@/app/PaneHeader";
import { IconButton, Switch, useSnackbar } from "@/ui";
import { SpecEditor } from "../triggers/SpecEditor";
import { SpecList } from "../triggers/SpecList";
import { ErrorState, ListSkeleton } from "../triggers/States";
import { TriggerFrame } from "../triggers/TriggerFrame";
import { useTriggerActions } from "../triggers/TriggersLayout";
import { copyText } from "../triggers/copy";
import { outcomeShape } from "../triggers/format";
import { useDelayed } from "../triggers/useDelayed";
import { useNow } from "../triggers/useNow";
import { Deliveries } from "./Deliveries";
import { TestPanel } from "./TestPanel";
import { WebhookForm } from "./WebhookForm";
import { SIGNATURE_WORDS, providerOf, statusLine } from "./model";
import { samplePayload } from "./sample";


export default function WebhookDetail() {
  const { name } = useParams({ strict: false });
  const q = useWebhook(name);
  const slow = useDelayed(q.isLoading);
  if (q.data) return <WebhookBody key={q.data.name} w={q.data} />;
  if (q.error) {
    const missing = isApiError(q.error) && q.error.code === "not_found";
    return (
      <>
        <PaneHeader title="Webhook" />
        <div className="trg-detail">
          <ErrorState what={missing ? "This webhook does not exist" : "The webhook did not load"} error={q.error} onRetry={() => void q.refetch()} />
        </div>
      </>
    );
  }
  return (
    <>
      <PaneHeader title="Webhook" />
      <div className="trg-detail">{slow ? <ListSkeleton rows={5} /> : <p className="visually-hidden">Loading the webhook.</p>}</div>
    </>
  );
}

function firstEvent(w: Webhook): string {
  const rules = Array.isArray(w.spec.rules) ? w.spec.rules : [];
  const ev = (rules[0] as { events?: { name?: string }[] } | undefined)?.events?.[0]?.name;
  return ev ?? "event";
}

function WebhookBody({ w }: { w: Webhook }) {
  const now = useNow();
  const qc = useQueryClient();
  const snackbar = useSnackbar();
  const { startCreate } = useTriggerActions();
  const canPut = useCan("webhook_put");
  const canDelete = useCan("webhook_delete");
  const canTest = useCan("webhook_test");
  const schema = useSpecSchema("webhooks").data ?? null;
  const deliveries = useDeliveries(w.name);
  const put = usePutWebhook(w.name);
  const setEnabled = useSetWebhookEnabled(w.name);
  const del = useDeleteWebhook(w.name);
  const provider = providerOf(w.spec);
  const [test, setTest] = useState(() => ({ event: firstEvent(w), payload: samplePayload(provider, firstEvent(w)) }));
  const [toggling, setToggling] = useState<boolean | null>(null);

  const latest = deliveries.data?.[0];
  const lastFailure = w.lastDelivery && (w.lastDelivery.outcome === "failed" || w.lastDelivery.outcome === "rejected") && latest?.id === w.lastDelivery.id ? (latest.reason ?? "It did not say why.") : null;
  const editable = w.managedBy.writable && canPut;
  const problems = w.conditions.filter((c) => c.status !== "True");

  const toggle = async (on: boolean) => {
    setToggling(on);
    try {
      await setEnabled.mutateAsync({ webhook: w, enabled: on });
      snackbar.show({ message: on ? "Turned on" : "Turned off" });
    } catch (e) {
      snackbar.show({ message: `Could not turn it ${on ? "on" : "off"}. ${e instanceof Error ? e.message : ""}` });
    } finally {
      setToggling(null);
    }
  };

  return (
    <TriggerFrame
      base="/webhooks"
      singular="webhook"
      title={w.name}
      status={statusLine(w, now)}
      shape={w.lastDelivery ? outcomeShape(w.lastDelivery.outcome) : "queued"}
      lastFailure={lastFailure}
      managedBy={w.managedBy}
      canCreate={canPut}
      canDelete={canDelete}
      onCopy={() => startCreate({ name: w.name, spec: w.spec })}
      version={w.version}
      onDelete={(v) => del.mutateAsync(v)}
      deleteWhat={
        <>
          <p>Deleting {w.name} stops it starting agents. Anything that posts to its address gets an error from then on.</p>
          <p>Runs it already started keep going.</p>
        </>
      }
      actions={<Switch label="Enabled" checked={toggling ?? w.enabled} disabled={!editable || toggling !== null} onChange={(on) => void toggle(on)} />}
    >
      <section className="trg-section" aria-labelledby="wh-start">
        <h2 id="wh-start" className="type-title-medium">
          What starts it
        </h2>
        <p className="type-body-large trg-muted">A delivery to this address is checked, then matched against the rules.</p>
        <div className="trg-address">
          <code className="type-body-large" data-testid="webhook-url">
            {w.url}
          </code>
          <IconButton icon="content_copy" label="Copy address" onClick={() => void copyText(w.url).then((ok) => snackbar.show({ message: ok ? "Address copied" : "Could not copy. Select the address and copy it by hand." }))} />
        </div>
        <div data-testid="signature">
          <p className="type-body-large">
            Signature: {w.signature.type}. {SIGNATURE_WORDS[w.signature.type] ?? ""}
          </p>
          <p className="type-body-medium trg-muted">
            Secret {w.signature.secretName}, key {w.signature.secretKey}. {w.signature.configured ? "Both exist in the cluster." : "The Secret or the key was not found, so every delivery is refused."} The value is never shown here.
          </p>
        </div>
        {problems.length > 0 && (
          <ul className="type-body-medium trg-unknown">
            {problems.map((c) => (
              <li key={c.type}>{c.message || c.reason || c.type}</li>
            ))}
          </ul>
        )}
      </section>

      <section className="trg-section" aria-labelledby="wh-deliveries">
        <h2 id="wh-deliveries" className="type-title-medium">
          Deliveries
        </h2>
        <Deliveries webhook={w.name} now={now} onTestWith={(event, payload) => setTest({ event, payload: JSON.stringify(payload, null, 2) })} />
      </section>

      {canTest && (
        <section className="trg-section" aria-labelledby="wh-test">
          <h2 id="wh-test" className="type-title-medium">
            Test
          </h2>
          <TestPanel webhook={w.name} event={test.event} payload={test.payload} onChange={(event, payload) => setTest({ event, payload })} />
        </section>
      )}

      <section className="trg-section" aria-labelledby="wh-edit">
        <h2 id="wh-edit" className="type-title-medium">
          {editable ? "Settings" : "Properties"}
        </h2>
        {editable ? (
          <SpecEditor
            kind="Webhook"
            name={w.name}
            spec={w.spec}
            version={w.version}
            schema={schema}
            readOnly={false}
            save={async (spec, version) => {
              const r = await put.mutateAsync({ spec, version });
              return { spec: r.spec, version: r.version };
            }}
            onConflict={(current) => {
              if (current) {
                qc.setQueryData(keys.webhook(w.name), current);
                qc.setQueryData<Webhook[]>(keys.webhooks, (l) => l?.map((x) => (x.name === w.name ? (current as Webhook) : x)));
              }
            }}
          >
            <WebhookForm variables={w.variables} schema={schema} />
          </SpecEditor>
        ) : (
          <>
            {w.managedBy.writable && <p className="type-body-medium trg-muted">Your login may look at this webhook, not change it.</p>}
            <SpecList spec={w.spec} />
          </>
        )}
      </section>
    </TriggerFrame>
  );
}
