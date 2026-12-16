import { useWebhooks } from "@/api";
import { TriggersLayout } from "../triggers/TriggersLayout";
import type { TriggerRow } from "../triggers/rows";
import { CreateWebhook } from "./CreateWebhook";
import type { WebhookDraft } from "./CreateWebhook";

export default function Webhooks() {
  const q = useWebhooks();
  const rows: TriggerRow[] | undefined = q.data?.map((w) => ({ id: w.id, name: w.name, enabled: w.enabled, agent: w.agent, lastRun: w.lastRun }));
  return (
    <TriggersLayout<TriggerRow, WebhookDraft>
      base="/webhooks"
      title="Webhooks"
      singular="webhook"
      rows={rows}
      isLoading={q.isLoading}
      error={q.error}
      onRetry={() => void q.refetch()}
      emptyText="A webhook starts an agent when something posts to its address, for example a merge request in GitLab."
      placeholder="Pick a webhook to see what starts it."
      renderCreate={(p) => <CreateWebhook {...p} />}
    />
  );
}
