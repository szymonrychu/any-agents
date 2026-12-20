import { useState } from "react";
import { useCan, useDelivery, useDeliveries, useReplayDelivery } from "@/api";
import type { Delivery } from "@/api";
import { Button, Icon, List, ListItem, StateShape, useSnackbar, Isolate } from "@/ui";
import { ago, outcomeShape, outcomeWord } from "../triggers/format";
import { ErrorState } from "../triggers/States";

export interface DeliveriesProps {
  webhook: string;
  now: number;
  /** Puts a delivery's event and payload in the test. */
  onTestWith?: (event: string, payload: Record<string, unknown>) => void;
}

/** The latest deliveries: what became of each in words, the payload when asked for, replay. */
export function Deliveries({ webhook, now, onTestWith }: DeliveriesProps) {
  const q = useDeliveries(webhook);
  const [open, setOpen] = useState<string | null>(null);
  if (q.error && !q.data) return <ErrorState what="The deliveries did not load" error={q.error} onRetry={() => void q.refetch()} />;
  if (!q.data) return <p className="type-body-medium trg-muted">Loading the deliveries.</p>;
  if (q.data.length === 0) return <p className="type-body-medium trg-muted">{webhook ? "Nothing has been delivered yet." : "Nothing was ignored."}</p>;
  return (
    <>
    <List kind="actions" label="Deliveries" className="trg-runs">
      {q.data.slice(0, 15).map((d) => (
        <ListItem
          key={d.id}
          leading={<StateShape state={outcomeShape(d.outcome)} decorative />}
          supporting={<Isolate>{reasonText(d)}</Isolate>}
          trailing={<Icon name={open === d.id ? "expand_less" : "expand_more"} />}
                    onClick={() => setOpen(open === d.id ? null : d.id)}
          data-testid="delivery-row"
        >
          {`${d.event}, ${outcomeWord(d.outcome)} ${ago(d.receivedAt, now)}`}
        </ListItem>
      ))}
    </List>
    {open && <DeliveryDetail webhook={webhook} id={open} all={q.data} now={now} onOpen={setOpen} onTestWith={onTestWith} />}
    </>
  );
}

function reasonText(d: Delivery): string {
  if (d.reason) return d.reason;
  return d.runId ? "Started or joined a run." : "No run was started.";
}

function DeliveryDetail({ webhook, id, all, now, onOpen, onTestWith }: { webhook: string; id: string; all: Delivery[]; now: number; onOpen: (id: string) => void; onTestWith: DeliveriesProps["onTestWith"] }) {
  const q = useDelivery(id);
  const replay = useReplayDelivery(webhook);
  const can = useCan("delivery_replay");
  const snackbar = useSnackbar();
  const d = q.data ?? all.find((x) => x.id === id);
  const replays = all.filter((x) => x.replayOf === id);
  return (
    <div className="trg-delivery" data-testid="delivery-detail">
      {q.error && <p role="alert" className="type-body-medium trg-unknown">The payload did not load.</p>}
      {d?.replayOf && (
        <p className="type-body-medium">
          A replay{d.replayedBy ? <> by <Isolate>{d.replayedBy}</Isolate></> : ""} of an earlier delivery.{" "}
          <Button variant="text" size="small" onClick={() => onOpen(d.replayOf!)}>
            Open the earlier delivery
          </Button>
        </p>
      )}
      {replays.map((r) => (
        <p key={r.id} className="type-body-medium">
          Replayed{r.replayedBy ? <> by <Isolate>{r.replayedBy}</Isolate></> : ""} {ago(r.receivedAt, now)}, {outcomeWord(r.outcome)}.{" "}
          <Button variant="text" size="small" onClick={() => onOpen(r.id)}>
            Open the replay
          </Button>
        </p>
      ))}
      {d?.payload && (
        <details>
          <summary className="type-label-large">Payload</summary>
          <pre className="trg-pre"><Isolate>{JSON.stringify(d.payload, null, 2)}</Isolate></pre>
        </details>
      )}
      <div className="trg-delivery__actions">
        {d?.payload && onTestWith && (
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
                onSuccess: (r) => {
                  onOpen(r.id);
                  snackbar.show({ message: `Replayed${r.replayedBy ? ` by ${r.replayedBy}` : ""} through the rules: ${outcomeWord(r.outcome)}.` });
                },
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
