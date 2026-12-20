package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

type deliveryRow struct {
	ID         int64     `db:"id"`
	Webhook    string    `db:"webhook"`
	Event      string    `db:"event"`
	Outcome    string    `db:"outcome"`
	Reason     string    `db:"reason"`
	GroupKey   string    `db:"group_key"`
	Payload    string    `db:"payload"`
	ReceivedAt time.Time `db:"received_at"`
	RunID      *int64    `db:"run_id"`
	ReplayOf   *int64    `db:"replay_of"`
	ReplayedBy []byte    `db:"replayed_by"`
}

const deliveryCols = `d.id, d.webhook, d.event, d.outcome, d.reason, d.group_key, d.payload, d.received_at, d.replay_of, d.replayed_by,
	(SELECT max(run_id) FROM run_events e WHERE e.delivery_id = d.id) AS run_id`

func (r deliveryRow) view(withPayload bool) contract.Delivery {
	d := contract.Delivery{ID: strconv.FormatInt(r.ID, 10), Webhook: r.Webhook, ReceivedAt: r.ReceivedAt, Event: r.Event,
		Outcome: contract.DeliveryOutcome(r.Outcome), Reason: r.Reason, GroupKey: r.GroupKey}
	if r.RunID != nil {
		d.RunID = strconv.FormatInt(*r.RunID, 10)
	}
	if r.ReplayOf != nil {
		d.ReplayOf = strconv.FormatInt(*r.ReplayOf, 10)
	}
	if len(r.ReplayedBy) > 0 {
		var by store.Actor
		if json.Unmarshal(r.ReplayedBy, &by) == nil {
			d.ReplayedBy = &contract.Actor{Subject: by.Subject, Name: by.Name, Kind: ops.ActorKind(by.Kind), Via: ops.Via(by.Via), Client: by.Client}
		}
	}
	if withPayload && r.Payload != "" {
		_ = json.Unmarshal([]byte(r.Payload), &d.Payload)
	}
	return d
}

type replayRow struct {
	Webhook    string          `db:"webhook"`
	Event      string          `db:"event"`
	IDKey      string          `db:"delivery_id"`
	GroupKey   string          `db:"group_key"`
	Work       json.RawMessage `db:"work"`
	ReceivedAt time.Time       `db:"received_at"`
}

func parseID(s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id < 1 {
		return 0, ops.NotFound("delivery not found")
	}
	return id, nil
}

// DeliveryList lists the deliveries, newest first.
func (s *Service) DeliveryList(ctx context.Context, in contract.DeliveryListIn) (ops.List[contract.Delivery], error) {
	out := ops.List[contract.Delivery]{Items: []contract.Delivery{}}
	limit := in.Limit.Or(ops.DefaultLimit)
	var before int64 = 1<<62 - 1
	if in.Cursor != "" {
		id, err := strconv.ParseInt(in.Cursor, 10, 64)
		if err != nil || id < 1 {
			return out, ops.Invalid("the cursor is not valid")
		}
		before = id
	}
	rows, err := store.Many[deliveryRow](ctx, s.Pool, `SELECT `+deliveryCols+` FROM deliveries d
		WHERE d.id < $1 AND ($2 = '' OR d.webhook = $2) AND ($3 = '' OR d.outcome = $3)
		AND ($5 = '' OR ($5 = 'global' AND NOT EXISTS (SELECT 1 FROM run_events e WHERE e.delivery_id = d.id AND e.run_id IS NOT NULL)) OR EXISTS (SELECT 1 FROM run_events e JOIN runs r ON r.id = e.run_id WHERE e.delivery_id = d.id AND r.project_id = $5))
		ORDER BY d.id DESC LIMIT $4`,
		before, in.Webhook, string(in.Outcome), limit+1, in.ProjectID)
	if err != nil {
		return out, err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		out.NextCursor = strconv.FormatInt(rows[limit-1].ID, 10)
	}
	for _, r := range rows {
		out.Items = append(out.Items, r.view(false))
	}
	return out, nil
}

// DeliveryGet shows one delivery with its event.
func (s *Service) DeliveryGet(ctx context.Context, in contract.DeliveryIDIn) (contract.Delivery, error) {
	id, err := parseID(in.ID)
	if err != nil {
		return contract.Delivery{}, err
	}
	row, err := store.One[deliveryRow](ctx, s.Pool, `SELECT `+deliveryCols+` FROM deliveries d WHERE d.id = $1`, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.Delivery{}, ops.NotFound("delivery not found")
	}
	if err != nil {
		return contract.Delivery{}, err
	}
	return row.view(true), nil
}

// DeliveryReplay queues the work of a delivery again, with the prompt it had. The replay, who asked
// and the runs it made are in one transaction, with an audit record and the delivery.received event.
func (s *Service) DeliveryReplay(ctx context.Context, in contract.DeliveryIDIn) (contract.Delivery, error) {
	id, err := parseID(in.ID)
	if err != nil {
		return contract.Delivery{}, err
	}
	actor := kube.ActorOf(ctx)
	var out contract.Delivery
	err = store.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		row, err := store.One[replayRow](ctx, tx, `SELECT webhook, event, delivery_id, group_key, work, received_at FROM deliveries WHERE id = $1 AND outcome = 'accepted' FOR UPDATE`, id)
		if errors.Is(err, pgx.ErrNoRows) {
			var reason string
			if tx.QueryRow(ctx, "SELECT reason FROM deliveries WHERE id = $1 AND outcome = 'ignored'", id).Scan(&reason) == nil {
				return ops.Invalid("an ignored delivery kept no work to replay (%s); send it again from the forge", reason)
			}
			return ops.NotFound("delivery not found")
		}
		if err != nil {
			return err
		}
		var works []storedWork
		if err := json.Unmarshal(row.Work, &works); err != nil {
			return err
		}
		actorJSON, _ := json.Marshal(actor)
		var replayID int64
		var received time.Time
		if err := tx.QueryRow(ctx, `INSERT INTO deliveries (provider, delivery_id, webhook, event, outcome, reason, payload, received_at, retain_until, group_key, work, replay_of, replayed_by)
			SELECT provider, delivery_id || '#replay-' || gen_random_uuid(), webhook, event, 'accepted', $4, payload, now(), now() + $3 * interval '1 second', group_key, work, id, $2
			FROM deliveries WHERE id = $1 RETURNING id, received_at`, id, actorJSON, s.Retention.Seconds(), "replayed by "+actorName(actor)).Scan(&replayID, &received); err != nil {
			return err
		}
		run, err := s.enqueue(ctx, tx, actor, replayID, row.Webhook, row.IDKey, row.Event, "replayed by "+actorName(actor), works)
		if err != nil {
			return err
		}
		replayText := strconv.FormatInt(replayID, 10)
		detail, _ := json.Marshal(map[string]any{"webhook": row.Webhook, "run_id": run, "replay_id": replayText})
		if _, err := tx.Exec(ctx, `INSERT INTO audit (actor, action, target, result, detail) VALUES ($1, 'delivery.replay', $2, 'ok', $3)`,
			actorJSON, in.ID, detail); err != nil {
			return err
		}
		out = contract.Delivery{ID: replayText, Webhook: row.Webhook, ReceivedAt: received, Event: row.Event, Outcome: contract.DeliveryAccepted,
			Reason: "replayed by " + actorName(actor), GroupKey: row.GroupKey, RunID: run, ReplayOf: in.ID,
			ReplayedBy: &contract.Actor{Subject: actor.Subject, Name: actor.Name, Kind: ops.ActorKind(actor.Kind), Via: ops.Via(actor.Via), Client: actor.Client}}
		_, err = store.AppendEvent(ctx, tx, store.NewEvent{Type: "delivery.received", Subject: store.Subject{Kind: "delivery", ID: replayText}, Actor: &actor, Data: out})
		return err
	})
	if err != nil {
		return contract.Delivery{}, err
	}
	s.Queue.Notify(ctx)
	return out, nil
}

func actorName(a store.Actor) string {
	if a.Name != "" {
		return a.Name
	}
	return a.Subject
}
