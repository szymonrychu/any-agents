import { useMemo } from "react";
import { useCan, useWebhooks } from "@/api";
import { TriggersLayout } from "../triggers/TriggersLayout";
import type { TriggerRow } from "../triggers/rows";
import { CreateWebhook } from "./CreateWebhook";
import type { WebhookCopy } from "./CreateWebhook";
import { rowOf } from "./model";

export default function Webhooks() {
  const q = useWebhooks();
  const canCreate = useCan("webhook_put");
  const rows = useMemo<TriggerRow[] | undefined>(() => q.data?.map(rowOf), [q.data]);
  return (
    <TriggersLayout<TriggerRow, WebhookCopy>
      base="/webhooks"
      title="Webhooks"
      singular="webhook"
      rows={rows}
      isLoading={q.isLoading}
      error={q.error}
      onRetry={() => void q.refetch()}
      emptyText="A webhook starts an agent when something posts to its address, for example a merge request in GitLab."
      canCreate={canCreate}
      placeholder="Pick a webhook to see what starts it."
      renderCreate={(p) => <CreateWebhook {...p} />}
    />
  );
}
