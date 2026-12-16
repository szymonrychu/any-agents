import { useQueryClient } from "@tanstack/react-query";
import { useParams } from "@tanstack/react-router";
import { useState } from "react";
import { isApiError, keys, useDeleteWebhook, useRotateWebhookSecret, useRunWebhookNow, useSetWebhookEnabled, useUpdateWebhook, useWebhook, useWebhookRuns } from "@/api";
import type { Webhook } from "@/api";
import { PaneHeader } from "@/app/PaneHeader";
import { Button, Dialog, IconButton, Select, TextField, useSnackbar } from "@/ui";
import { AgentSelect } from "../triggers/AgentSelect";
import { RunsList } from "../triggers/RunsList";
import { ErrorState, ListSkeleton } from "../triggers/States";
import { useTriggerActions } from "../triggers/TriggersLayout";
import { copyText } from "../triggers/copy";
import { ago, countText, failed, parseCount, payloadKeys, runShape, samplePayload } from "../triggers/format";
import { PromptField } from "../triggers/PromptField";
import { TriggerFrame } from "../triggers/TriggerFrame";
import { useDelayed } from "../triggers/useDelayed";
import { useEditable } from "../triggers/useEditable";
import { useNow } from "../triggers/useNow";
import { SecretDialog } from "./SecretDialog";
import { TestSend } from "./TestSend";
import { SIGNATURE_HELP, formOf, inputOf, signatureOptions, statusLine, validate } from "./form";
import type { WebhookForm } from "./form";

export default function WebhookDetail() {
  const { id } = useParams({ strict: false });
  const q = useWebhook(id);
  const slow = useDelayed(q.isLoading);
  if (q.data) return <WebhookBody key={q.data.id} w={q.data} />;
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

function WebhookBody({ w }: { w: Webhook }) {
  const now = useNow();
  const qc = useQueryClient();
  const snackbar = useSnackbar();
  const { startCreate } = useTriggerActions();
  const runs = useWebhookRuns(w.id);
  const update = useUpdateWebhook(w.id);
  const setEnabled = useSetWebhookEnabled(w.id);
  const runNow = useRunWebhookNow(w.id);
  const del = useDeleteWebhook(w.id);
  const rotate = useRotateWebhookSecret(w.id);

  const editable = useEditable<WebhookForm>(formOf(w), w.version);
  const f = editable.value;
  const errors = validate(f);
  const shown = (k: keyof WebhookForm) => (editable.changed.includes(k) ? errors[k] : undefined);
  const [payload, setPayload] = useState(() => samplePayload(w.variables));
  const [asking, setAsking] = useState(false);
  const [secret, setSecret] = useState<string | null>(null);
  const [testOpen, setTestOpen] = useState(false);

  const variables = [...new Set([...w.variables, ...(payloadKeys(payload) ?? [])])];
  const lastFailure = w.lastRun && failed(w.lastRun) ? (w.lastRun.message ?? "It did not say why.") : null;

  const doRotate = async () => {
    setAsking(false);
    try {
      const r = await rotate.mutateAsync();
      setSecret(r.secret.value);
    } catch (e) {
      snackbar.show({ message: `Could not rotate the secret. ${e instanceof Error ? e.message : ""}`.trim() });
    }
  };

  return (
    <>
      <TriggerFrame
        base="/webhooks"
        singular="webhook"
        title={w.name}
        status={statusLine(w, now)}
        shape={w.lastRun ? runShape(w.lastRun.state) : "queued"}
        lastFailure={lastFailure}
        enabled={w.enabled}
        onToggle={(on) => setEnabled.mutateAsync(on)}
        onRunNow={() => runNow.mutateAsync()}
        onDuplicate={() => startCreate({ ...f, enabled: false, name: `${w.name} copy` })}
        onDelete={() => del.mutateAsync()}
        deleteWhat={
          <>
            <p>
              Deleting {w.name} stops it starting {w.agent} runs. Anything that posts to its address gets an error from then on.
            </p>
            <p>Runs it already started keep going.</p>
          </>
        }
        editable={editable}
        theirsChangedBy={w.changedBy}
        save={() => update.mutateAsync(inputOf(f, w.enabled, editable.baseVersion))}
        onConflict={(current) => qc.setQueryData(keys.webhook(w.id), current)}
        blockedReason={Object.keys(errors).length > 0 ? "Fix the fields marked with an error first." : undefined}
      >
        <section className="trg-section" aria-labelledby="wh-start">
          <h2 id="wh-start" className="type-title-medium">
            What starts it
          </h2>
          <p className="type-body-large trg-muted">A request to this address starts {f.agent || "the agent"}.</p>
          <div className="trg-address">
            <code className="type-body-large" data-testid="webhook-url">
              {w.url}
            </code>
            <IconButton
              icon="content_copy"
              label="Copy address"
              onClick={() =>
                void copyText(w.url).then((ok) => snackbar.show({ message: ok ? "Address copied" : "Could not copy. Select the address and copy it by hand." }))
              }
            />
          </div>
          <Select
            label="Signature method"
            value={f.signature}
            onChange={(v) => editable.set({ signature: v })}
            options={signatureOptions(f.signature)}
            helper={SIGNATURE_HELP[f.signature] ?? "This method is not known to the console."}
          />
          {f.signature !== "none" && (
            <div className="trg-secret-row">
              <p className="type-body-large">Secret rotated {ago(w.secretRotatedAt, now)}.</p>
              <Button variant="outlined" icon="sync" onClick={() => setAsking(true)} disabled={rotate.isPending}>
                Rotate secret
              </Button>
            </div>
          )}
          <Button
            variant="text"
            className="trg-test-toggle"
            trailingIcon={testOpen ? "expand_less" : "expand_more"}
            aria-expanded={testOpen}
            aria-controls="wh-test"
            onClick={() => setTestOpen((o) => !o)}
          >
            Send a test
          </Button>
          {testOpen && (
            <div id="wh-test">
              <TestSend id={w.id} payload={payload} onPayload={setPayload} prompt={f.prompt} dirty={editable.dirty} />
            </div>
          )}
        </section>

        <section className="trg-section" aria-labelledby="wh-prompt">
          <h2 id="wh-prompt" className="type-title-medium">
            Prompt
          </h2>
          <PromptField
            value={f.prompt}
            onChange={(v) => editable.set({ prompt: v })}
            variables={variables}
            hideLabel
            variablesHelp="They come from the payload."
            error={shown("prompt")}
          />
        </section>

        <section className="trg-section" aria-labelledby="wh-agent">
          <h2 id="wh-agent" className="type-title-medium">
            Agent and limits
          </h2>
          <TextField label="Name" value={f.name} onChange={(e) => editable.set({ name: e.target.value })} error={shown("name")} autoComplete="off" />
          <AgentSelect value={f.agent} onChange={(v) => editable.set({ agent: v })} error={shown("agent")} />
          <TextField
            label="Runs per day"
            type="number"
            inputMode="numeric"
            min={1}
            value={countText(f.maxRunsPerDay)}
            onChange={(e) => editable.set({ maxRunsPerDay: parseCount(e.target.value) })}
            error={shown("maxRunsPerDay")}
            helper="When it is reached, more requests are skipped and shown in the recent runs."
          />
        </section>

        <section className="trg-section" aria-labelledby="wh-runs">
          <h2 id="wh-runs" className="type-title-medium">
            Recent runs
          </h2>
          <RunsList runs={runs.data} loading={runs.isLoading} error={runs.error} onRetry={() => void runs.refetch()} now={now} />
        </section>
      </TriggerFrame>

      <Dialog
        open={asking}
        alert
        title="Rotate the secret?"
        onClose={() => setAsking(false)}
        actions={
          <>
            <Button variant="text" onClick={() => setAsking(false)}>
              Cancel
            </Button>
            <Button variant="filled" onClick={() => void doRotate()}>
              Rotate secret
            </Button>
          </>
        }
      >
        <p className="type-body-large">
          The old secret stops working at once. Senders that still use it are refused until you give them the new one, and you see the new one only one time.
        </p>
      </Dialog>
      <SecretDialog secret={secret} title="New secret" onDone={() => setSecret(null)} />
    </>
  );
}
