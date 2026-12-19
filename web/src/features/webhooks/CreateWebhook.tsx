import { useState } from "react";
import { isApiError, useAgents, useCreateWebhook, useExposedSecrets, useWebhookNamespace } from "@/api";
import { Select, TextArea, TextField } from "@/ui";
import { SecretPicker } from "../settings/form/fields";
import { AgentSelect } from "../triggers/AgentSelect";
import { CreateDialogFrame } from "../triggers/CreateDialog";
import { PromptField } from "../triggers/PromptField";
import type { CreateDialogProps } from "../triggers/TriggersLayout";
import { copyName, NAME_RULE } from "../triggers/specdoc";
import { EVENTS, PROVIDERS, copiedSpec, emptyDraft, newWebhookSpec, validateDraft } from "./model";
import type { Provider, WebhookDraft } from "./model";
import { useWebhooks } from "@/api";

/** Set for "Copy as new": the spec of the webhook to copy. */
export interface WebhookCopy {
  name: string;
  spec: Record<string, unknown>;
}

const ACTIONS: Record<Provider, string> = { GitHub: "opened, reopened, synchronize", GitLab: "opened, synchronize", Generic: "" };
const SOURCES: Record<Provider, { label: string; helper: string }> = {
  GitHub: { label: "Repositories", helper: "owner/name, one per line. A delivery from any other repository is ignored." },
  GitLab: { label: "Projects", helper: "The project number, then its path if you like, one per line." },
  Generic: { label: "", helper: "" },
};

export function CreateWebhook({ initial, onClose, onCreated }: CreateDialogProps<WebhookCopy>) {
  const agents = useAgents();
  const existing = useWebhooks().data?.map((w) => w.name) ?? [];
  const create = useCreateWebhook();
  const secrets = useExposedSecrets(useWebhookNamespace()).data ?? [];
  const [d, setD] = useState<WebhookDraft>(() => ({ ...emptyDraft(), ...(initial ? { name: copyName(initial.name, existing) } : {}) }));
  const [attempted, setAttempted] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const set = (patch: Partial<WebhookDraft>) => setD((x) => ({ ...x, ...patch }));

  const agent = d.agent || agents.data?.find((a) => a.ready)?.name || "";
  const value = { ...d, agent };
  const errors = initial ? (NAME_RULE.test(d.name) ? {} : { name: "Use lower case letters, digits and hyphens, such as github-reviews." }) : validateDraft(value);
  const shown = (k: keyof WebhookDraft) => (attempted ? (errors as Record<string, string | undefined>)[k] : undefined);

  const submit = async () => {
    setAttempted(true);
    setError(null);
    if (Object.keys(errors).length > 0) return;
    try {
      const w = await create.mutateAsync({ name: d.name, spec: initial ? copiedSpec(initial.spec) : newWebhookSpec(value) });
      onCreated(w.name);
    } catch (e) {
      setError(isApiError(e) && e.code === "conflict" ? "A webhook with this name exists. Pick another name." : e instanceof Error ? e.message : "Something went wrong.");
    }
  };

  const nameField = <TextField label="Name" value={d.name} onChange={(e) => set({ name: e.target.value })} error={shown("name")} autoComplete="off" autoCapitalize="off" spellCheck={false} helper="It is also the end of the address senders post to." />;

  if (initial) {
    return (
      <CreateDialogFrame title="Copy as new webhook" submitLabel="Create webhook" dirty busy={create.isPending} error={error} onSubmit={() => void submit()} onClose={onClose}>
        <p className="type-body-medium trg-muted">The copy has everything of {initial.name} and starts off, so the two do not both answer the same deliveries. Turn it on when it is ready.</p>
        {nameField}
      </CreateDialogFrame>
    );
  }

  const kinds = EVENTS[d.provider];
  return (
    <CreateDialogFrame title="New webhook" submitLabel="Create webhook" dirty={d.name !== "" || d.prompt !== emptyDraft().prompt} busy={create.isPending} error={error} onSubmit={() => void submit()} onClose={onClose}>
      {nameField}
      <Select
        label="Provider"
        value={d.provider}
        onChange={(v) => set({ provider: v as Provider, event: EVENTS[v as Provider][0] ?? "", actions: ACTIONS[v as Provider], sources: "" })}
        options={PROVIDERS.map((p) => ({ value: p, label: p }))}
      />
      <SecretPicker shapes={secrets} name={d.secretName} secretKey={d.secretKey} required onName={(v) => set({ secretName: v })} onKey={(v) => set({ secretKey: v })} nameError={shown("secretName")} keyError={shown("secretKey")} />
      <p className="type-body-small trg-muted">The Secret in the cluster that holds the shared secret. Its value is never typed here.</p>
      {d.provider !== "Generic" ? (
        <>
          <TextArea label={SOURCES[d.provider].label} value={d.sources} rows={3} onChange={(e) => set({ sources: e.target.value })} error={shown("sources")} helper={SOURCES[d.provider].helper} />
          <TextArea label="Who may send and author" value={d.people} rows={2} onChange={(e) => set({ people: e.target.value })} error={shown("people")} helper="Logins, one per line. Anyone else is ignored." />
        </>
      ) : (
        <TextField label="Event name" value={d.genericEvent} onChange={(e) => set({ genericEvent: e.target.value })} error={shown("genericEvent")} autoComplete="off" helper="The one event name every delivery has." />
      )}
      {d.provider !== "Generic" && (
        <>
          <Select label="Event the rule listens to" value={d.event} onChange={(v) => set({ event: v })} options={kinds.map((k) => ({ value: k, label: k }))} error={shown("event")} />
          <TextField label="Actions" value={d.actions} onChange={(e) => set({ actions: e.target.value })} autoComplete="off" helper="Separated by commas. Empty is every action." />
        </>
      )}
      <AgentSelect value={agent} onChange={(v) => set({ agent: v })} error={shown("agent")} />
      <PromptField label="Prompt" value={d.prompt} onChange={(v) => set({ prompt: v })} variables={[]} variablesHelp="A Go template, such as {{.Event}} and {{.Repository}}. The editor lists every variable after you create it." error={shown("prompt")} />
    </CreateDialogFrame>
  );
}
