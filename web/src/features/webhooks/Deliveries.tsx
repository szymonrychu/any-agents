import { useState } from "react";
import { useCan, useDelivery, useDeliveries, useMe, useReplayDelivery } from "@/api";
import type { Delivery } from "@/api";
import { Button, Icon, List, ListItem, StateShape, useSnackbar } from "@/ui";
import { ago, outcomeShape, outcomeWord } from "../triggers/format";
import { ErrorState } from "../triggers/States";

export interface DeliveriesProps {
  webhook: string;
  now: number;
  /** Puts a delivery's event and payload in the test. */
  onTestWith: (event: string, payload: Record<string, unknown>) => void;
}

/** The latest deliveries: what became of each in words, the payload when asked for, replay. */
export function Deliveries({ webhook, now, onTestWith }: DeliveriesProps) {
  const q = useDeliveries(webhook);
  const [open, setOpen] = useState<string | null>(null);
  if (q.error && !q.data) return <ErrorState what="The deliveries did not load" error={q.error} onRetry={() => void q.refetch()} />;
  if (!q.data) return <p className="type-body-medium trg-muted">Loading the deliveries.</p>;
  if (q.data.length === 0) return <p className="type-body-large trg-muted">Nothing has been delivered yet.</p>;
  return (
    <>
    <List kind="actions" label="Deliveries" className="trg-runs">
      {q.data.slice(0, 15).map((d) => (
        <ListItem
          key={d.id}
          leading={<StateShape state={outcomeShape(d.outcome)} decorative />}
          supporting={reasonText(d)}
          trailing={<Icon name={open === d.id ? "expand_less" : "expand_more"} />}
                    onClick={() => setOpen(open === d.id ? null : d.id)}
          data-testid="delivery-row"
        >
          {`${d.event}, ${outcomeWord(d.outcome)} ${ago(d.receivedAt, now)}`}
        </ListItem>
      ))}
    </List>
    {open && <DeliveryDetail webhook={webhook} id={open} onTestWith={onTestWith} />}
    </>
  );
}

function reasonText(d: Delivery): string {
  if (d.reason) return d.reason;
  return d.runId ? "Started or joined a run." : "No run was started.";
}

function DeliveryDetail({ webhook, id, onTestWith }: { webhook: string; id: string; onTestWith: DeliveriesProps["onTestWith"] }) {
  const q = useDelivery(id);
  const replay = useReplayDelivery(webhook);
  const can = useCan("delivery_replay");
  const snackbar = useSnackbar();
  const me = useMe().data;
  const d = q.data;
  return (
    <div className="trg-delivery" data-testid="delivery-detail">
      {q.error && <p role="alert" className="type-body-medium trg-unknown">The payload did not load.</p>}
      {d?.payload && (
        <details>
          <summary className="type-label-large">Payload</summary>
          <pre className="trg-pre">{JSON.stringify(d.payload, null, 2)}</pre>
        </details>
      )}
      <div className="trg-delivery__actions">
        {d?.payload && (
          <Button variant="text" size="small" onClick={() => onTestWith(d.event, d.payload!)}>
            Test with this payload
          </Button>
        )}
        {can && (
          <Button
            variant="outlined"
            size="small"
            icon="refresh"
            disabled={replay.isPending}
            onClick={() =>
              replay.mutate(id, {
                onSuccess: (r) => snackbar.show({ message: `Replayed${me ? ` by ${me.name}` : ""} through the rules: ${outcomeWord(r.outcome)}.` }),
                onError: (e) => snackbar.show({ message: `Could not replay it. ${e.message}` }),
              })
            }
          >
            Replay
          </Button>
        )}
      </div>
    </div>
  );
}
