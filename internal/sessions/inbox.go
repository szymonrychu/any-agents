package sessions

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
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
	inboxClaimed   = "claimed"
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
	ClaimedAt *time.Time `db:"claimed_at"`
	EndedAt   *time.Time `db:"ended_at"`
}

const inboxCols = "id, text, lane, state, reason, created_at, claimed_at, ended_at"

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

// SessionInboxPoll implements contract.Sessions. With wait it long polls for a pending message and
// claims the ones it returns.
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
		// A message that waited longer than the send waits for an ack is expired, never handed out late.
		if _, err := s.o.Pool.Exec(ctx, "UPDATE session_inbox SET state = 'expired', ended_at = now() WHERE session_id = $1 AND state = 'pending' AND created_at <= now() - make_interval(secs => $2)",
			in.ID, s.o.InboxTimeout.Seconds()); err != nil {
			return contract.SessionInboxPollOut{}, err
		}
		// Taking the rows and marking them claimed is one statement, so two polls never get the same message.
		rows, err := store.Many[inboxRow](ctx, s.o.Pool, `UPDATE session_inbox SET state = 'claimed', claimed_at = now()
			WHERE id IN (SELECT id FROM session_inbox WHERE session_id = $1 AND state = 'pending' ORDER BY created_at, id LIMIT $2 FOR UPDATE SKIP LOCKED)
			RETURNING `+inboxCols, in.ID, inboxLimit)
		if err != nil {
			return contract.SessionInboxPollOut{}, err
		}
		slices.SortFunc(rows, func(a, b inboxRow) int {
			return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ID, b.ID))
		})
		if len(rows) > 0 {
			notify(ctx, s.o.Pool, in.ID)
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
	reason := strings.TrimSpace(in.Reason)
	if in.Result == inboxDelivered {
		reason = ""
	}
	r, err := store.One[inboxRow](ctx, s.o.Pool, `UPDATE session_inbox SET state = $3, reason = $4, ended_at = now()
		WHERE id = $1 AND session_id = $2 AND state = 'claimed' RETURNING `+inboxCols, in.Msg, in.ID, in.Result, s.o.Mask(reason))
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

// inboxRunning is the run states of a turn that could take a message; a run waiting for input is not one.
const inboxRunning = "('starting', 'running', 'waiting_approval', 'recovering')"

// turnRunning reports whether the session is working, waiting for an approval or held by an active run.
func (s *Service) turnRunning(ctx context.Context, db store.DB, r row) (bool, error) {
	switch r.State {
	case string(contract.SessionWaitingInput):
		return false, nil
	case string(contract.SessionWorking), string(contract.SessionWaitingApproval):
		return true, nil
	}
	var run bool
	err := db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM runs WHERE session_id = $1 AND state IN "+inboxRunning+")", r.ID).Scan(&run)
	return run, err
}

// pollerFresh reports whether the harness of the session polled the inbox lately.
func pollerFresh(ctx context.Context, db store.DB, id string) (bool, error) {
	var fresh bool
	err := db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM session_inbox_pollers WHERE session_id = $1 AND polled_at > now() - make_interval(secs => $2))",
		id, inboxPollerFresh.Seconds()).Scan(&fresh)
	return fresh, err
}

// everPolled reports whether the harness of the session ever polled the inbox, however long ago.
func everPolled(ctx context.Context, db store.DB, id string) (bool, error) {
	var ok bool
	err := db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM session_inbox_pollers WHERE session_id = $1)", id).Scan(&ok)
	return ok, err
}

// harnessReads reports whether the session is running and its harness polled the inbox lately. Running
// is working, waiting for an approval or an active run; a session waiting for input is not running a
// turn that could take a message.
func (s *Service) harnessReads(ctx context.Context, db store.DB, r row) (bool, error) {
	if ok, err := s.turnRunning(ctx, db, r); err != nil || !ok {
		return false, err
	}
	return pollerFresh(ctx, db, r.ID)
}

// inboxID is the id of an inbox row: the idempotency id of a send with a key, else a fresh one.
func inboxID(actor ops.Actor, session, key string) string {
	if key == "" {
		return uuid.NewString()
	}
	return sendKey(actor, session, key)
}

// inboxLane is the lane of a send, regular when none is given.
func inboxLane(lane string) (string, error) {
	switch lane {
	case "":
		return "regular", nil
	case "regular", "interrupt":
		return lane, nil
	}
	return "", ops.Invalid("lane must be regular or interrupt")
}

const approvalNotice = "not delivered: the session is waiting for a tool approval; send again after it is answered"

// offerLive puts the message into the inbox of a session whose harness reads it. offered is false when
// the message must be queued. A session waiting for an approval answers the notice at once, with no row:
// an inbox row would only be refused. An id that an earlier call left refused for an approval is offered
// again; any other row of the id stays as it is.
func (s *Service) offerLive(ctx context.Context, db store.DB, r row, id, text, lane string) (offered bool, err error) {
	// A PTY session (its harness polled once) waiting for an approval answers the notice at once, fresh
	// poll or not; a session that never polled keeps the queue path.
	if r.State == string(contract.SessionWaitingApproval) {
		if polled, err := everPolled(ctx, db, r.ID); err != nil {
			return false, err
		} else if polled {
			return false, ops.Conflict(approvalNotice, nil)
		}
	}
	ok, err := s.harnessReads(ctx, db, r)
	if err != nil || !ok {
		return false, err
	}
	tag, err := db.Exec(ctx, `INSERT INTO session_inbox (id, session_id, text, lane) VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET state = 'pending', reason = '', created_at = now(), claimed_at = NULL, ended_at = NULL
		WHERE session_inbox.state = 'refused' AND session_inbox.reason = $5`, id, r.ID, text, lane, ReasonApprovalPending)
	return err == nil && tag.RowsAffected() > 0, err
}

// sameInbox checks that an inbox row holds the message of the call.
func sameInbox(m inboxRow, text, lane string) error {
	if m.Text != text || m.Lane != lane {
		return ops.Conflict("this idempotency_key was used before with another message", nil)
	}
	return nil
}

// sendKeyed sends with an idempotency key. Under an advisory lock of the inbox id (not the "idem:" lock
// of the queue, which the enqueue takes itself) it chooses the path once: a key used before is answered
// from what that call left (its inbox row or its queued run), a new one is offered to the inbox or
// queued in the same transaction, so concurrent calls with the key see the choice of the first. The
// transaction waits for nothing but Postgres locks; the wait for the ack is after the commit.
func (s *Service) sendKeyed(ctx context.Context, r row, in contract.SessionSendIn, lane, title string) (contract.SessionSendOut, error) {
	actor, _ := ops.ActorFrom(ctx)
	id := inboxID(actor, r.ID, in.IdempotencyKey)
	var queued contract.SessionSendOut
	var waitInbox, offered, enqueued bool
	err := store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		waitInbox, offered, enqueued = false, false, false
		if err := store.Lock(ctx, tx, "inbox:"+id); err != nil {
			return err
		}
		m, err := store.One[inboxRow](ctx, tx, "SELECT "+inboxCols+" FROM session_inbox WHERE id = $1", id)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return err
		default:
			if err := sameInbox(m, in.Text, lane); err != nil {
				return err
			}
			// A refusal for an approval does not take the key: the retry is offered again or queued.
			if m.State != inboxRefused || strings.TrimSpace(m.Reason) != ReasonApprovalPending {
				waitInbox = true
				return nil
			}
		}
		var taken bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM idempotency_keys WHERE key = $1)", id).Scan(&taken); err != nil {
			return err
		}
		if !taken {
			if offered, err = s.offerLive(ctx, tx, r, id, in.Text, lane); err != nil {
				return err
			}
			if offered {
				waitInbox = true
				return nil
			}
		}
		queued, err = s.sendTx(ctx, tx, r, in.Text, in.IdempotencyKey, title)
		enqueued = err == nil
		return err
	})
	if err != nil {
		return queued, err
	}
	if enqueued {
		s.o.Queue.Notify(ctx)
	}
	if !waitInbox {
		return queued, nil
	}
	if offered {
		notify(ctx, s.o.Pool, r.ID)
	}
	out, handled, err := s.awaitInbox(ctx, r, id, in.Text, lane)
	if err != nil || handled {
		return out, err
	}
	// The inbox did not take it (expired or refused): the queue run of the first call answers, or this call queues it.
	return s.send(ctx, r, in.Text, in.IdempotencyKey, title)
}

// sendLive offers the message to the harness of a running session and waits for its ack. handled is
// false when the message was not delivered and must be queued.
func (s *Service) sendLive(ctx context.Context, r row, in contract.SessionSendIn, lane string) (out contract.SessionSendOut, handled bool, err error) {
	actor, _ := ops.ActorFrom(ctx)
	id := inboxID(actor, r.ID, in.IdempotencyKey)
	offered, err := s.offerLive(ctx, s.o.Pool, r, id, in.Text, lane)
	if err != nil || !offered {
		return out, false, err
	}
	notify(ctx, s.o.Pool, r.ID)
	return s.awaitInbox(ctx, r, id, in.Text, lane)
}

// polledSince reports whether the harness polled the inbox after it claimed the message.
func (s *Service) polledSince(ctx context.Context, id string) (bool, error) {
	var ok bool
	err := s.o.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM session_inbox i JOIN session_inbox_pollers p ON p.session_id = i.session_id
		WHERE i.id = $1 AND p.polled_at > i.claimed_at)`, id).Scan(&ok)
	return ok, err
}

// awaitInbox waits for the end of one inbox message. A message still pending after the inbox timeout is
// expired and queued. One the harness claimed may be typed already, so it is not queued while the
// harness may still ack it: see settleClaimed.
func (s *Service) awaitInbox(ctx context.Context, r row, id, text, lane string) (out contract.SessionSendOut, handled bool, err error) {
	start := time.Now()
	pendingBy := start.Add(s.o.InboxTimeout)
	claimCap := start.Add(s.o.InboxClaimCap)
	for {
		changed := s.o.Hub.Changed()
		m, err := store.One[inboxRow](ctx, s.o.Pool, "SELECT "+inboxCols+" FROM session_inbox WHERE id = $1", id)
		if err != nil {
			return out, false, err
		}
		if err := sameInbox(m, text, lane); err != nil {
			return out, false, err
		}
		var wake time.Duration
		switch m.State {
		case inboxDelivered:
			out = contract.SessionSendOut{Disposition: contract.Delivered}
			if run, err := s.activeRunOf(ctx, s.o.Pool, r.ID); err == nil && run != 0 {
				out.RunID = itoa(run)
			}
			return out, true, nil
		case inboxRefused:
			if strings.TrimSpace(m.Reason) == ReasonApprovalPending {
				return out, false, ops.Conflict(approvalNotice, nil)
			}
			return out, false, nil
		case inboxExpired:
			return out, false, nil
		case inboxPending:
			if wake = time.Until(pendingBy); wake <= 0 {
				// Expire only a message that is still pending, so a poll that claims it meanwhile wins.
				if err := s.expireInbox(ctx, id, inboxPending, ""); err != nil {
					return out, false, err
				}
				continue
			}
		case inboxClaimed:
			var settled bool
			if wake, settled, err = s.settleClaimed(ctx, r, id, claimCap); err != nil {
				return out, false, err
			} else if settled {
				continue
			}
		}
		if !s.o.Hub.Wait(ctx, changed, wake) && ctx.Err() != nil {
			// A claimed message stays as it is: the harness may type it.
			_ = s.expireInbox(context.WithoutCancel(ctx), id, inboxPending, "")
			return out, false, ctx.Err()
		}
	}
}

// settleClaimed decides what a message the harness claimed but did not ack becomes. The harness acks
// each message before it polls again, so:
//   - a poll after the claim means it handled the message: delivered (reason "no ack"), whatever the
//     turn does now;
//   - else, while the turn runs and the poller is fresh, the harness may still be typing it: keep
//     waiting, up to claimCap, and look again after wake;
//   - else (the turn ended, the harness is gone, or the cap passed) the message is expired, to be queued.
//
// settled is true when the row changed state, and the caller reads it again. Both updates apply to a
// row still claimed, so an ack that comes meanwhile wins.
func (s *Service) settleClaimed(ctx context.Context, r row, id string, claimCap time.Time) (wake time.Duration, settled bool, err error) {
	polled, err := s.polledSince(ctx, id)
	if err != nil {
		return 0, false, err
	}
	if polled {
		if _, err := s.o.Pool.Exec(ctx, "UPDATE session_inbox SET state = 'delivered', reason = 'no ack', ended_at = now() WHERE id = $1 AND state = 'claimed'", id); err != nil {
			return 0, false, err
		}
		slog.Warn("inbox message claimed by the harness but never acked; answered delivered", "session", r.ID, "message", id)
		return 0, true, nil
	}
	if left := time.Until(claimCap); left > 0 {
		cur, err := getRow(ctx, s.o.Pool, r.ID)
		if err != nil {
			return 0, false, err
		}
		running, err := s.turnRunning(ctx, s.o.Pool, cur)
		if err != nil {
			return 0, false, err
		}
		fresh := false
		if running {
			if fresh, err = pollerFresh(ctx, s.o.Pool, r.ID); err != nil {
				return 0, false, err
			}
		}
		if running && fresh {
			return min(left, claimRecheck(s.o.InboxTimeout)), false, nil
		}
	}
	if err := s.expireInbox(ctx, id, inboxClaimed, "no ack"); err != nil {
		return 0, false, err
	}
	slog.Warn("inbox message claimed by a harness that never acked and polled no more; queued", "session", r.ID, "message", id)
	return 0, true, nil
}

// claimRecheck is how often a send looks again at a claimed message when no wakeup comes.
func claimRecheck(timeout time.Duration) time.Duration {
	return min(timeout, 3*time.Second)
}

// expireInbox expires a message that is still in state from, so a poll or an ack that came meanwhile wins.
func (s *Service) expireInbox(ctx context.Context, id, from, reason string) error {
	_, err := s.o.Pool.Exec(ctx, "UPDATE session_inbox SET state = 'expired', reason = $3, ended_at = now() WHERE id = $1 AND state = $2", id, from, reason)
	return err
}
