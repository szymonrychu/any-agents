import { useState } from "react";
import { useAgents, useCreateWebhook } from "@/api";
import type { Webhook } from "@/api";
import { Select, TextField } from "@/ui";
import { AgentSelect } from "../triggers/AgentSelect";
import { CreateDialogFrame } from "../triggers/CreateDialog";
import { PromptField } from "../triggers/PromptField";
import type { CreateDialogProps } from "../triggers/TriggersLayout";
import { SecretDialog } from "./SecretDialog";
import { SIGNATURE_HELP, SIGNATURES, inputOf, validate } from "./form";
import type { WebhookForm } from "./form";

export type WebhookDraft = Partial<WebhookForm> & { enabled?: boolean };

const EMPTY: WebhookForm = { name: "", signature: "hmac-sha256", agent: "", prompt: "", maxRunsPerDay: 10 };

export function CreateWebhook({ initial, onClose, onCreated }: CreateDialogProps<WebhookDraft>) {
  const agents = useAgents();
  const create = useCreateWebhook();
  const [form, setForm] = useState<WebhookForm>({ ...EMPTY, ...initial });
  const [attempted, setAttempted] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [made, setMade] = useState<{ webhook: Webhook; secret: string } | null>(null);
  const set = (patch: Partial<WebhookForm>) => setForm((f) => ({ ...f, ...patch }));

  // Until the person picks, the first agent that is ready is the agent.
  const agent = form.agent || agents.data?.find((a) => a.ready)?.name || "";
  const value = { ...form, agent };
  const errors = validate(value);
  const shown = (k: keyof WebhookForm) => (attempted ? errors[k] : undefined);

  const submit = async () => {
    setAttempted(true);
    setError(null);
    if (Object.keys(errors).length > 0) return;
    try {
      const r = await create.mutateAsync(inputOf(value, initial?.enabled ?? true));
      if (value.signature === "none") onCreated(r.webhook.id);
      else setMade({ webhook: r.webhook, secret: r.secret.value });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Something went wrong.");
    }
  };

  return (
    <>
      {!made && (
        <CreateDialogFrame
          title={initial ? "Duplicate webhook" : "New webhook"}
          submitLabel="Create webhook"
          dirty={form.name !== "" || form.prompt !== "" || initial !== undefined}
          busy={create.isPending}
          error={error}
          onSubmit={() => void submit()}
          onClose={onClose}
        >
          {initial?.enabled === false && <p className="type-body-medium trg-muted">The copy starts off, so it does not run twice. Turn it on when it is ready.</p>}
          <TextField label="Name" value={form.name} onChange={(e) => set({ name: e.target.value })} error={shown("name")} autoComplete="off" />
          <Select
            label="What starts it: signature method"
            value={form.signature}
            onChange={(v) => set({ signature: v })}
            options={SIGNATURES.map((s) => ({ ...s }))}
            helper={`A request to the address starts it. ${SIGNATURE_HELP[form.signature] ?? ""}`}
          />
          <AgentSelect value={agent} onChange={(v) => set({ agent: v })} error={shown("agent")} />
          <PromptField
            value={form.prompt}
            onChange={(v) => set({ prompt: v })}
            variables={[]}
            variablesHelp="Write {{name}} to use a field of the payload. After you send a test, the fields are listed here."
            error={shown("prompt")}
          />
        </CreateDialogFrame>
      )}
      <SecretDialog
        secret={made?.secret ?? null}
        title="Webhook created"
        onDone={() => {
          const id = made?.webhook.id;
          setMade(null);
          if (id) onCreated(id);
        }}
      />
    </>
  );
}
