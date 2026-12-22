package sessions

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/store"
)

// The live inbox: a PTY harness pulls the messages sent to its running turn with session_inbox_poll and
// answers each with session_inbox_ack. Pull, not a push over A2A, because kagent refuses a send to a
// working session.
const (
	inboxLimit = 20
	// inboxPollerFresh is how long after its last poll a session counts as one with a harness that reads
	// the inbox; the poll is capped at maxWait, so a live harness always polls inside it.
	inboxPollerFresh = maxWait + 30*time.Second

	inboxPending   = "pending"
	inboxDelivered = "delivered"
	inboxRefused   = "refused"
	inboxExpired   = "expired"

	// ReasonApprovalPending is the reason a harness gives while a tool approval waits.
	ReasonApprovalPending = "approval_pending"
)

type inboxRow struct {
	ID        string     `db:"id"`
	Text      string     `db:"text"`
	Lane      string     `db:"lane"`
	State     string     `db:"state"`
	Reason    string     `db:"reason"`
	CreatedAt time.Time  `db:"created_at"`
	EndedAt   *time.Time `db:"ended_at"`
}

const inboxCols = "id, text, lane, state, reason, created_at, ended_at"

// ownSession checks that the caller is the agent actor of the session id.
func ownSession(ctx context.Context, id string) error {
	a, _ := ops.ActorFrom(ctx)
	if a.Kind != ops.ActorAgent {
		return ops.Forbidden("only the harness of a session reads its inbox")
	}
	if own, ok := signin.SessionOf(a); !ok || own != id {
		return ops.NotFound("session not found")
	}
	return nil
}

// SessionInboxPoll implements contract.Sessions. With wait it long polls for a pending message.
func (s *Service) SessionInboxPoll(ctx context.Context, in contract.SessionInboxPollIn) (contract.SessionInboxPollOut, error) {
	if err := ownSession(ctx, in.ID); err != nil {
		return contract.SessionInboxPollOut{}, err
	}
	var wait time.Duration
	if in.Wait != "" {
		d, err := time.ParseDuration(in.Wait)
		if err != nil || d < 0 {
			return contract.SessionInboxPollOut{}, ops.Invalid("wait must be a duration such as 25s")
		}
		wait = min(d, maxWait)
	}
	if _, err := getRow(ctx, s.o.Pool, in.ID); err != nil {
		return contract.SessionInboxPollOut{}, err
	}
	deadline := time.Now().Add(wait)
	for {
		changed := s.o.Hub.Changed()
		if _, err := s.o.Pool.Exec(ctx, `INSERT INTO session_inbox_pollers (session_id) VALUES ($1)
			ON CONFLICT (session_id) DO UPDATE SET polled_at = now()`, in.ID); err != nil {
			return contract.SessionInboxPollOut{}, err
		}
		rows, err := store.Many[inboxRow](ctx, s.o.Pool, "SELECT "+inboxCols+" FROM session_inbox WHERE session_id = $1 AND state = 'pending' ORDER BY created_at, id LIMIT $2", in.ID, inboxLimit)
		if err != nil {
			return contract.SessionInboxPollOut{}, err
		}
		if len(rows) > 0 || time.Until(deadline) <= 0 {
			out := contract.SessionInboxPollOut{Messages: []contract.InboxMessage{}}
			for _, r := range rows {
				out.Messages = append(out.Messages, contract.InboxMessage{ID: r.ID, Text: r.Text, Lane: r.Lane, CreatedAt: r.CreatedAt})
			}
			return out, nil
		}
		if !s.o.Hub.Wait(ctx, changed, time.Until(deadline)) && ctx.Err() != nil {
			return contract.SessionInboxPollOut{}, ctx.Err()
		}
	}
}

// SessionInboxAck implements contract.Sessions. A message that ended already answers its state.
func (s *Service) SessionInboxAck(ctx context.Context, in contract.SessionInboxAckIn) (contract.SessionInboxAckOut, error) {
	if err := ownSession(ctx, in.ID); err != nil {
		return contract.SessionInboxAckOut{}, err
	}
	if in.Result != inboxDelivered && in.Result != inboxRefused {
		return contract.SessionInboxAckOut{}, ops.Invalid("result must be delivered or refused")
	}
	reason := in.Reason
	if in.Result == inboxDelivered {
		reason = ""
	}
	r, err := store.One[inboxRow](ctx, s.o.Pool, `UPDATE session_inbox SET state = $3, reason = $4, ended_at = now()
		WHERE id = $1 AND session_id = $2 AND state = 'pending' RETURNING `+inboxCols, in.Msg, in.ID, in.Result, s.o.Mask(reason))
	if errors.Is(err, pgx.ErrNoRows) {
		r, err = store.One[inboxRow](ctx, s.o.Pool, "SELECT "+inboxCols+" FROM session_inbox WHERE id = $1 AND session_id = $2", in.Msg, in.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return contract.SessionInboxAckOut{}, ops.NotFound("message not found")
		}
	} else if err == nil {
		notify(ctx, s.o.Pool, in.ID)
	}
	if err != nil {
		return contract.SessionInboxAckOut{}, err
	}
	return contract.SessionInboxAckOut{ID: r.ID, State: r.State, Reason: r.Reason}, nil
}

// harnessReads reports whether the session is running and its harness polled the inbox lately.
func (s *Service) harnessReads(ctx context.Context, r row) (bool, error) {
	running := r.State == string(contract.SessionWorking) || r.State == string(contract.SessionWaitingInput) || r.State == string(contract.SessionWaitingApproval)
	if !running {
		run, err := s.activeRunOf(ctx, s.o.Pool, r.ID)
		if err != nil || run == 0 {
			return false, err
		}
	}
	var fresh bool
	err := s.o.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM session_inbox_pollers WHERE session_id = $1 AND polled_at > now() - make_interval(secs => $2))",
		r.ID, inboxPollerFresh.Seconds()).Scan(&fresh)
	return fresh, err
}

// sendLive offers the message to the harness of a running session and waits for its ack. handled is
// false when the message was not delivered and must be queued.
func (s *Service) sendLive(ctx context.Context, r row, in contract.SessionSendIn) (out contract.SessionSendOut, handled bool, err error) {
	lane := in.Lane
	if lane == "" {
		lane = "regular"
	}
	if lane != "regular" && lane != "interrupt" {
		return out, false, ops.Invalid("lane must be regular or interrupt")
	}
	ok, err := s.harnessReads(ctx, r)
	if err != nil || !ok {
		return out, false, err
	}
	actor, _ := ops.ActorFrom(ctx)
	id := uuid.NewString()
	if in.IdempotencyKey != "" {
		id = "send:" + actor.Subject + ":" + r.ID + ":" + in.IdempotencyKey
	}
	if _, err := s.o.Pool.Exec(ctx, `INSERT INTO session_inbox (id, session_id, text, lane) VALUES ($1, $2, $3, $4) ON CONFLICT (id) DO NOTHING`,
		id, r.ID, in.Text, lane); err != nil {
		return out, false, err
	}
	notify(ctx, s.o.Pool, r.ID)
	deadline := time.Now().Add(s.o.InboxTimeout)
	for {
		changed := s.o.Hub.Changed()
		m, err := store.One[inboxRow](ctx, s.o.Pool, "SELECT "+inboxCols+" FROM session_inbox WHERE id = $1", id)
		if err != nil {
			return out, false, err
		}
		if m.State == inboxPending && time.Until(deadline) <= 0 {
			// Expire only a message that is still pending, so a late ack cannot also deliver it.
			if _, err := s.o.Pool.Exec(ctx, "UPDATE session_inbox SET state = 'expired', ended_at = now() WHERE id = $1 AND state = 'pending'", id); err != nil {
				return out, false, err
			}
			continue
		}
		switch m.State {
		case inboxDelivered:
			out = contract.SessionSendOut{Disposition: contract.Delivered}
			if run, err := s.activeRunOf(ctx, s.o.Pool, r.ID); err == nil && run != 0 {
				out.RunID = itoa(run)
			}
			return out, true, nil
		case inboxRefused:
			if strings.TrimSpace(m.Reason) == ReasonApprovalPending {
				return out, false, ops.Conflict("not delivered: the session is waiting for a tool approval; send again after it is answered", nil)
			}
			return out, false, nil
		case inboxExpired:
			return out, false, nil
		}
		if !s.o.Hub.Wait(ctx, changed, time.Until(deadline)) && ctx.Err() != nil {
			_, _ = s.o.Pool.Exec(context.WithoutCancel(ctx), "UPDATE session_inbox SET state = 'expired', ended_at = now() WHERE id = $1 AND state = 'pending'", id)
			return out, false, ctx.Err()
		}
	}
}
