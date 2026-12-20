package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/szymonrychu/any-agents/internal/reach"
	"github.com/szymonrychu/any-agents/internal/store"
)

// AgentCapacity is what the substrate says about the room for an agent's sessions.
type AgentCapacity struct {
	// Ready is false while the agent has no golden snapshot or is not served.
	Ready bool
	// Pool is the worker pool whose slots the agent's sessions use.
	Pool string
	// FreeSlots is the number of sessions the pool can still take, as the substrate shows it now.
	FreeSlots int
	// CanEverFit is false when a session of the agent is larger than the pool can ever hold.
	CanEverFit bool
}

// Capacity answers per agent. The dispatcher calls it at most once per agent in a step.
type Capacity interface {
	Agent(ctx context.Context, agent string) (AgentCapacity, error)
}

// Started is the session and the turn that a Start made or found.
type Started struct {
	SessionID string
	TurnID    string
}

// Starter sends the work of a run to the agent. Sending the same message id again must give the
// same session and turn, never a second one: the dispatcher resends after every restart.
type Starter interface {
	Start(ctx context.Context, run Run, messageID string) (Started, error)
	// Stop ends the session of a run that was cancelled while it was being started. It must work
	// for a session that is already stopped.
	Stop(ctx context.Context, run Run, sessionID string) error
}

// The answers of a Starter that are not a start, or not a stop. An error that matches none of them is
// as unclear as ErrUnclear.
var (
	// ErrNoRoom: the pool has no room. Nothing was accepted.
	ErrNoRoom = errors.New("no room for the session")
	// ErrNotAccepted: the agent did not accept the message and a retry is safe.
	ErrNotAccepted = errors.New("message not accepted")
	// ErrUnclear: the answer was lost, so the message may have been accepted.
	ErrUnclear = errors.New("start answer unclear")
	// ErrUnreachable: the agent platform could not be reached, by a start or a stop. What became of
	// the message is as unclear, but that says nothing about the run and never ends it.
	ErrUnreachable = errors.New("agent platform unreachable")
	// ErrStartInvalid: the start can never work, for example an unknown agent.
	ErrStartInvalid = errors.New("start is invalid")
)

// The crash points. A test hook sees them in this order; a real build has no hook.
const (
	// CrashClaimed is after the claim committed and before the message is sent.
	CrashClaimed = "claimed"
	// CrashSent is after the answer came and before it is stored.
	CrashSent = "sent"
	// CrashRecorded is after the start is stored.
	CrashRecorded = "recorded"
)

// StepResult counts what one Step did.
type StepResult struct {
	Released  int // held runs that became queued
	Resumed   int // starts of a dead dispatcher that this step sent again
	Started   int // runs recorded as started by this step
	Blocked   int // queued runs that stay, each with its wait reason
	Refused   int // starts that were refused or unclear and wait for a retry
	Failed    int // runs that failed in the start
	LeaseLost int // starts whose lease another dispatcher took over
}

// Dispatcher takes queued runs by priority and age, checks them and starts them.
type Dispatcher struct {
	svc      *Service
	capacity Capacity
	starter  Starter
	owner    string
	crash    func(point string)
	poll     time.Duration
}

// DispatcherOption configures a Dispatcher.
type DispatcherOption func(*Dispatcher)

// WithOwner names the dispatcher in the leases it takes; the default is unique per Dispatcher.
func WithOwner(owner string) DispatcherOption { return func(d *Dispatcher) { d.owner = owner } }

// WithCrashHook calls f at each crash point, for tests that cut the process off.
func WithCrashHook(f func(point string)) DispatcherOption { return func(d *Dispatcher) { d.crash = f } }

// WithPollInterval sets how long the loop waits for a hint before it looks again.
func WithPollInterval(p time.Duration) DispatcherOption { return func(d *Dispatcher) { d.poll = p } }

// NewDispatcher returns a Dispatcher over svc.
func NewDispatcher(svc *Service, c Capacity, s Starter, opts ...DispatcherOption) *Dispatcher {
	d := &Dispatcher{svc: svc, capacity: c, starter: s, owner: "dispatcher/" + uuid.NewString(), poll: 2 * time.Second}
	for _, o := range opts {
		o(d)
	}
	return d
}

func (d *Dispatcher) at(point string) {
	if d.crash != nil {
		d.crash(point)
	}
}

// Run steps in a loop until ctx ends: after every hint of the NOTIFY channel, and at least every
// poll interval, because a hint can be lost.
func (d *Dispatcher) Run(ctx context.Context) error {
	var listener *pgxpool.Conn
	if c, err := d.svc.pool.Acquire(ctx); err == nil {
		if _, err := c.Exec(ctx, "LISTEN "+NotifyChannel); err == nil {
			listener = c
			defer func() {
				_, _ = c.Exec(context.WithoutCancel(ctx), "UNLISTEN *")
				c.Release()
			}()
		} else {
			c.Release()
		}
	}
	for {
		if _, err := d.Step(ctx); err != nil && ctx.Err() == nil {
			slog.Error("dispatcher step", "err", err)
		}
		wctx, cancel := context.WithTimeout(ctx, d.poll)
		if listener != nil {
			_, _ = listener.Conn().WaitForNotification(wctx)
		} else {
			<-wctx.Done()
		}
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

// Step does one round of work: it releases held runs whose window ended, finishes starts that a
// dead dispatcher left behind, and then goes through the queued runs in order, starting each one
// that passes every check. It is deterministic for a given database, clock, Capacity and Starter.
// A run that fails a check never holds back the runs behind it.
func (d *Dispatcher) Step(ctx context.Context) (StepResult, error) {
	var res StepResult
	var errs []error
	fail := func(what string, id int64, err error) {
		if id != 0 {
			err = fmt.Errorf("%s run %d: %w", what, id, err)
		} else {
			err = fmt.Errorf("%s: %w", what, err)
		}
		if ctx.Err() == nil { // a step cut short by shutdown is not an error worth logging
			slog.Error("dispatcher step", "err", err)
		}
		errs = append(errs, err)
	}
	released, err := d.svc.ReleaseHeld(ctx)
	if err != nil {
		fail("release held runs", 0, err)
	}
	res.Released = released
	now, err := d.svc.now(ctx, d.svc.pool)
	if err != nil {
		return res, errors.Join(append(errs, err)...)
	}
	stale, err := store.Many[idRow](ctx, d.svc.pool, "SELECT id, agent FROM runs WHERE state = 'starting' AND lease_until < $1 ORDER BY id", now)
	if err != nil {
		fail("list stale starts", 0, err)
	}
	for _, r := range stale {
		if ctx.Err() != nil {
			return res, errors.Join(append(errs, ctx.Err())...)
		}
		if err := d.resume(ctx, r.ID, &res); err != nil {
			fail("resume", r.ID, err)
		}
	}
	flagged, err := store.Many[idRow](ctx, d.svc.pool, `SELECT id, agent FROM runs WHERE cancel_requested_at IS NOT NULL
		AND state IN ('running', 'waiting_approval', 'waiting_input', 'recovering') ORDER BY id`)
	if err != nil {
		fail("list cancel requests", 0, err)
	}
	for _, r := range flagged {
		if err := d.resolveCancel(ctx, r.ID); err != nil {
			fail("cancel", r.ID, err)
		}
	}
	cands, err := store.Many[idRow](ctx, d.svc.pool, "SELECT id, agent FROM runs WHERE state = 'queued' ORDER BY priority DESC, queued_at, id")
	if err != nil {
		fail("list queued runs", 0, err)
	}
	caps := map[string]capAnswer{}
	for _, c := range cands {
		if ctx.Err() != nil {
			return res, errors.Join(append(errs, ctx.Err())...)
		}
		a, ok := caps[c.Agent]
		if !ok {
			a.cap, a.err = d.capacity.Agent(ctx, c.Agent)
			caps[c.Agent] = a
		}
		if err := d.consider(ctx, c.ID, a, &res); err != nil {
			fail("consider", c.ID, err)
		}
	}
	return res, errors.Join(errs...)
}

type idRow struct {
	ID    int64  `db:"id"`
	Agent string `db:"agent"`
}

type capAnswer struct {
	cap AgentCapacity
	err error
}

// consider checks one queued run and either stores why it waits or claims it and starts it.
func (d *Dispatcher) consider(ctx context.Context, id int64, a capAnswer, res *StepResult) error {
	var claimed *claim
	err := store.InTx(ctx, d.svc.pool, func(tx pgx.Tx) error {
		claimed = nil
		// One lock for every decision: the checks read what other starts have claimed, so two
		// dispatchers must not decide at the same time.
		if err := store.Lock(ctx, tx, "dispatch"); err != nil {
			return err
		}
		now, err := d.svc.now(ctx, tx)
		if err != nil {
			return err
		}
		r, err := store.One[Run](ctx, tx, "SELECT "+runCols+" FROM runs WHERE id = $1 AND state = 'queued' FOR UPDATE SKIP LOCKED", id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // taken by another dispatcher, or no longer queued
		}
		if err != nil {
			return err
		}
		if r.NotAfter != nil && !r.NotAfter.After(now) {
			return d.cancelNow(ctx, tx, r, "stale: not started by "+r.NotAfter.UTC().Format("2006-01-02 15:04:05")+" UTC", now)
		}
		reason, err := d.check(ctx, tx, r, a, now)
		if err != nil {
			return err
		}
		if reason != nil {
			res.Blocked++
			return d.storeReason(ctx, tx, r, reason)
		}
		claimed, err = d.claim(ctx, tx, r, a.cap, now)
		return err
	})
	if err != nil || claimed == nil {
		return err
	}
	d.at(CrashClaimed)
	return d.drive(ctx, *claimed, res)
}

// storeReason writes the wait reason when it changed, keeping since while the code stays.
func (d *Dispatcher) storeReason(ctx context.Context, tx pgx.Tx, r Run, reason *WaitReason) error {
	old := r.WaitReason
	if old != nil && old.Code == reason.Code {
		reason.Since = old.Since
		if old.Message == reason.Message && sameTime(old.Until, reason.Until) {
			return nil
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE runs SET wait_reason = $2, updated_at = $3 WHERE id = $1", r.ID, jsonArg(reason), reason.Since); err != nil {
		return err
	}
	if old != nil && old.Code == reason.Code {
		return nil // only the text or the end moved: not worth an event
	}
	r.WaitReason = reason
	return runEvent(ctx, tx, "run.updated", r, store.System)
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// check runs the checks in CheckOrder and returns the first that fails.
func (d *Dispatcher) check(ctx context.Context, tx pgx.Tx, r Run, a capAnswer, now time.Time) (*WaitReason, error) {
	p := d.svc.Policy()
	wait := func(code WaitCode, until *time.Time, format string, args ...any) *WaitReason {
		return &WaitReason{Code: code, Message: fmt.Sprintf(format, args...), Since: now, Until: until}
	}
	// paused
	var pausedAgent, pauseReason string
	err := tx.QueryRow(ctx, "SELECT agent, reason FROM queue_pauses WHERE agent IN ('', $1) ORDER BY agent DESC LIMIT 1", r.Agent).Scan(&pausedAgent, &pauseReason)
	switch {
	case err == nil && pausedAgent == "":
		return wait(WaitPaused, nil, "The whole queue is paused%s", suffix(pauseReason)), nil
	case err == nil:
		return wait(WaitPaused, nil, "Runs of %s are paused%s", r.Agent, suffix(pauseReason)), nil
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	// not_before, and the wait after a refused start
	if until := latest(r.NotBefore, r.RetryUntil); until != nil && until.After(now) {
		at := until.UTC().Format("2006-01-02 15:04:05")
		if r.RetryUntil == nil || !r.RetryUntil.Equal(*until) || r.RetryCode == "" {
			return wait(WaitNotBefore, until, "This run may not start before %s UTC", at), nil
		}
		w := wait(WaitCode(r.RetryCode), until, "Waiting before the next attempt, until %s UTC", at)
		if r.Refusals > 0 {
			w.Message, w.Details = refusalText(r.Refusals, r.LastRefusal, at), refusalDetails(r.Refusals, r.LastRefusal)
		}
		return w, nil
	}
	// agent_not_ready
	if a.err != nil {
		return wait(WaitKagentUnavailable, nil, "The agent platform could not be asked about %s: %s", r.Agent, d.svc.safe(a.err.Error())), nil
	}
	if !a.cap.Ready {
		return wait(WaitAgentNotReady, nil, "Agent %s is not ready", r.Agent), nil
	}
	// group_busy
	if r.GroupKey != "" {
		var other int64
		err := tx.QueryRow(ctx, `SELECT id FROM runs WHERE group_key = $1 AND agent = $2 AND id <> $3
			AND state IN ('starting', 'running', 'waiting_approval', 'waiting_input', 'recovering') LIMIT 1`, r.GroupKey, r.Agent, r.ID).Scan(&other)
		if err == nil {
			return wait(WaitGroupBusy, nil, "Run %d of the same group is still active", other), nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	// agent_limit
	if limit := p.AgentLimits[r.Agent]; limit > 0 {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM runs WHERE agent = $1 AND id <> $2
			AND state IN ('starting', 'running', 'waiting_approval', 'waiting_input', 'recovering')`, r.Agent, r.ID).Scan(&n); err != nil {
			return nil, err
		}
		if n >= limit {
			return wait(WaitAgentLimit, nil, "Agent %s already has %d active runs (limit %d)", r.Agent, n, limit), nil
		}
	}
	// quota
	// A run that was counted when it first started is not checked again for its later attempts.
	counted := false
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM quotas WHERE run_id = $1)", r.ID).Scan(&counted); err != nil {
		return nil, err
	}
	if q, ok := p.Quotas[r.Agent]; ok && q.Max > 0 && r.GroupKey != "" && !counted {
		rows, err := store.Many[startedRow](ctx, tx, `SELECT started_at FROM quotas WHERE agent = $1 AND group_key = $2
			AND cleared_at IS NULL AND started_at > $3 ORDER BY started_at`, r.Agent, r.GroupKey, now.Add(-q.Window))
		if err != nil {
			return nil, err
		}
		if len(rows) >= q.Max {
			until := rows[len(rows)-q.Max].StartedAt.Add(q.Window)
			return wait(WaitQuota, &until, "%d of %d runs for this group were started in the last %s; the next may start at %s UTC",
				len(rows), q.Max, q.Window, until.UTC().Format("2006-01-02 15:04:05")), nil
		}
	}
	// session_too_large
	if !a.cap.CanEverFit {
		return wait(WaitSessionTooLarge, nil, "A session of %s does not fit pool %q, not even when it is empty", r.Agent, a.cap.Pool), nil
	}
	// no_slot: the slots that were handed out count as used until the substrate shows them
	var reserved int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM runs WHERE pool = $1 AND id <> $2 AND (state = 'starting'
		OR (state IN ('running', 'waiting_approval', 'waiting_input', 'recovering') AND slot_until > $3))`, a.cap.Pool, r.ID, now).Scan(&reserved); err != nil {
		return nil, err
	}
	if a.cap.FreeSlots-reserved <= 0 {
		return wait(WaitNoSlot, nil, "No free slot in pool %q (%d free, %d of them handed out already)", a.cap.Pool, a.cap.FreeSlots, reserved), nil
	}
	return nil, nil
}

func refusalText(n int, last, at string) string {
	word := "refusals"
	if n == 1 {
		word = "refusal"
	}
	return fmt.Sprintf("The agent platform did not accept the start (%d %s in a row, last: %s); the next try is at %s UTC", n, word, last, at)
}

func refusalDetails(n int, last string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"refusals": n, "last_refusal": last})
	return b
}

type startedRow struct {
	StartedAt time.Time `db:"started_at"`
}

func suffix(reason string) string {
	if reason == "" {
		return ""
	}
	return ": " + reason
}

func latest(a, b *time.Time) *time.Time {
	switch {
	case a == nil:
		return b
	case b == nil || a.After(*b):
		return a
	}
	return b
}

// claim moves a queued run to starting under this dispatcher's lease and inserts its attempt, whose
// message id is fixed from now on.
type claim struct {
	run       Run
	messageID string
	attempt   int
	// expiring is true for the last send of a start that stayed unclear for VerifyFor.
	expiring bool
}

func (d *Dispatcher) claim(ctx context.Context, tx pgx.Tx, r Run, c AgentCapacity, now time.Time) (*claim, error) {
	// A run that continues a parent run takes the parent's session when the parent has one, even
	// when the parent failed. After a cancelled parent it starts a new session. A recovery keeps
	// its own session.
	continueSession := r.ContinueSessionID
	if r.ParentRunID != nil && r.ContinueMessage == "" {
		var parentState State
		var parentSession string
		if err := tx.QueryRow(ctx, "SELECT state, session_id FROM runs WHERE id = $1", *r.ParentRunID).Scan(&parentState, &parentSession); err != nil {
			return nil, err
		}
		switch {
		case parentState == StateCancelled:
			continueSession = ""
		case continueSession == "":
			continueSession = parentSession
		}
	}
	kind := AttemptStart
	switch {
	case r.ContinueMessage != "":
		kind = AttemptRecover
	case continueSession != "":
		kind = AttemptContinue
	}
	number := r.Attempt + 1
	messageID := fmt.Sprintf("run/%d/%d", r.ID, number)
	if _, err := tx.Exec(ctx, `INSERT INTO run_attempts (run_id, number, kind, message_id, state, created_at) VALUES ($1, $2, $3, $4, 'pending', $5)`,
		r.ID, number, string(kind), messageID, now); err != nil {
		return nil, err
	}
	started, err := store.One[Run](ctx, tx, `UPDATE runs SET state = 'starting', attempt = $2, pool = $3, lease_owner = $4, lease_until = $5,
		wait_reason = NULL, continue_session_id = $6, retry_until = NULL, retry_code = '', updated_at = $7 WHERE id = $1 RETURNING `+runCols,
		r.ID, number, c.Pool, d.owner, now.Add(d.svc.Policy().Lease), continueSession, now)
	if err != nil {
		return nil, err
	}
	return &claim{run: started, messageID: messageID, attempt: number}, runEvent(ctx, tx, "run.updated", started, store.System)
}

// resume takes over a start whose dispatcher stopped before it recorded the answer, and sends the
// message again with the same id. An answer that stays unclear for too long ends the run, but only
// after one more send has looked for the session and stopped it.
func (d *Dispatcher) resume(ctx context.Context, id int64, res *StepResult) error {
	var c *claim
	err := store.InTx(ctx, d.svc.pool, func(tx pgx.Tx) error {
		c = nil
		now, err := d.svc.now(ctx, tx)
		if err != nil {
			return err
		}
		r, err := store.One[Run](ctx, tx, `UPDATE runs SET lease_owner = $2, lease_until = $3, updated_at = $4
			WHERE id = $1 AND state = 'starting' AND lease_until < $4 RETURNING `+runCols, id, d.owner, now.Add(d.svc.Policy().Lease), now)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // another dispatcher was first
		}
		if err != nil {
			return err
		}
		a, err := store.One[Attempt](ctx, tx, "SELECT "+attemptCols+" FROM run_attempts WHERE run_id = $1 AND number = $2", r.ID, r.Attempt)
		if err != nil {
			return err
		}
		var created time.Time
		if err := tx.QueryRow(ctx, "SELECT created_at FROM run_attempts WHERE run_id = $1 AND number = $2", r.ID, r.Attempt).Scan(&created); err != nil {
			return err
		}
		// An unclear start that is too old gets one last send: the same id finds the session if there
		// is one, and the session is stopped before the run ends.
		unclear, err := reach.Since(ctx, tx, created, now)
		if err != nil {
			return err
		}
		c = &claim{run: r, messageID: a.MessageID, attempt: r.Attempt, expiring: a.State == "verifying" && unclear > d.svc.Policy().VerifyFor}
		return nil
	})
	if err != nil || c == nil {
		return err
	}
	res.Resumed++
	return d.drive(ctx, *c, res)
}

// drive sends the message of a claimed run and stores what came back.
func (d *Dispatcher) drive(ctx context.Context, c claim, res *StepResult) error {
	// Whether the message may have been sent is written before it is sent. An attempt that is still
	// "pending" was never sent, so a cancel request ends the run without a send. Any other attempt
	// may have made a session, and sending the same id again is the only way to find it, so it is
	// sent again even when a cancel was requested; the session is stopped afterwards.
	lost, early := res.LeaseLost, false
	if err := d.settle(ctx, c, res, func(tx pgx.Tx, r Run, now time.Time) error {
		var state string
		if err := tx.QueryRow(ctx, "SELECT state FROM run_attempts WHERE run_id = $1 AND number = $2 FOR UPDATE", c.run.ID, c.attempt).Scan(&state); err != nil {
			return err
		}
		if state != "pending" {
			return nil
		}
		if r.CancelRequestedAt != nil {
			early = true
			return d.cancelNow(ctx, tx, r, "cancelled before the start was sent", now)
		}
		_, err := tx.Exec(ctx, "UPDATE run_attempts SET state = 'sending' WHERE run_id = $1 AND number = $2", c.run.ID, c.attempt)
		return err
	}); err != nil {
		return err
	}
	if early || res.LeaseLost > lost {
		return nil
	}
	sctx, cancel := context.WithTimeout(ctx, d.svc.Policy().StartTimeout)
	started, err := d.starter.Start(sctx, c.run, c.messageID)
	cancel()
	d.at(CrashSent)
	p := d.svc.Policy()
	switch {
	case err == nil && c.expiring:
		return d.endUnclear(ctx, c, res, &started, "the start was unclear for too long; the session it made was found and stopped")
	case err == nil:
		before := res.Started
		err := d.settle(ctx, c, res, func(tx pgx.Tx, r Run, now time.Time) error { return d.record(ctx, tx, r, c, started, now, res) })
		if err != nil {
			return err
		}
		if res.Started > before {
			d.at(CrashRecorded)
			// A cancel that came while the start was in flight is settled now that the session is known.
			return d.resolveCancel(ctx, c.run.ID)
		}
		return nil
	case errors.Is(err, ErrNoRoom):
		return d.settle(ctx, c, res, func(tx pgx.Tx, r Run, now time.Time) error {
			w := WaitReason{Code: WaitNoSlot, Message: "The start was refused because the pool has no room"}
			return d.requeue(ctx, tx, r, c, w, p.RefusedRetry, r.Refusals, r.LastRefusal, now, res)
		})
	case errors.Is(err, ErrNotAccepted):
		return d.settle(ctx, c, res, func(tx pgx.Tx, r Run, now time.Time) error {
			n, last := r.Refusals+1, d.svc.safe(err.Error())
			after := p.NotAcceptedBackoff
			for i := 1; i < n && after < p.NotAcceptedMax; i++ {
				after *= 2
			}
			after = min(after, p.NotAcceptedMax)
			w := WaitReason{Code: WaitRetryBackoff, Message: refusalText(n, last, now.Add(after).UTC().Format("2006-01-02 15:04:05")), Details: refusalDetails(n, last)}
			return d.requeue(ctx, tx, r, c, w, after, n, last, now, res)
		})
	case errors.Is(err, ErrStartInvalid):
		return d.settle(ctx, c, res, func(tx pgx.Tx, r Run, now time.Time) error {
			return d.failStart(ctx, tx, r, Outcome{Code: "start_invalid", Message: d.svc.safe(err.Error())}, now, res)
		})
	case c.expiring && !errors.Is(err, ErrUnreachable): // unclear again, and out of time: no session can be found to stop
		return d.endUnclear(ctx, c, res, nil, "the start was sent but its answer never became clear; a session may still be running, check by hand")
	default: // ErrUnclear, ErrUnreachable and anything else: the message may have been accepted
		return d.settle(ctx, c, res, func(tx pgx.Tx, r Run, now time.Time) error {
			if _, err := tx.Exec(ctx, "UPDATE run_attempts SET state = 'verifying', detail = $3 WHERE run_id = $1 AND number = $2", c.run.ID, c.attempt, d.svc.safe(err.Error())); err != nil {
				return err
			}
			// The lease runs out soon, and the next step sends the same message id again.
			if _, err := tx.Exec(ctx, "UPDATE runs SET lease_until = $2, updated_at = $3 WHERE id = $1", c.run.ID, now.Add(p.RefusedRetry), now); err != nil {
				return err
			}
			res.Refused++
			return nil
		})
	}
}

// cancelNow ends a run on a request that was stored on it.
func (d *Dispatcher) cancelNow(ctx context.Context, tx pgx.Tx, r Run, message string, now time.Time) error {
	if err := finishStopped(ctx, tx, r, Outcome{Code: "cancelled", Message: message}, now); err != nil {
		return err
	}
	done, err := getRun(ctx, tx, r.ID, false)
	if err != nil {
		return err
	}
	return runEvent(ctx, tx, "run.updated", done, store.System)
}

// stop calls Stop under its own timeout.
func (d *Dispatcher) stop(ctx context.Context, r Run, session string) error {
	sctx, cancel := context.WithTimeout(ctx, d.svc.Policy().StopTimeout)
	defer cancel()
	return d.starter.Stop(sctx, r, session)
}

// stopFailed records a failed stop on the run, so that a person can see it: the count, the masked
// last error and the next try are in the wait reason, and an event goes out. The run stays active and
// keeps its slot for as long as it takes, because the session may still be running; after StopGiveUp
// of reachable time it shows stop_not_confirmed and needs a person. A stop that could not reach the
// agent platform is no try.
func (d *Dispatcher) stopFailed(ctx context.Context, id int64, stopErr error) error {
	last := d.svc.safe(stopErr.Error())
	err := store.InTx(ctx, d.svc.pool, func(tx pgx.Tx) error {
		now, err := d.svc.now(ctx, tx)
		if err != nil {
			return err
		}
		r, err := getRun(ctx, tx, id, true)
		if err != nil {
			return err
		}
		p := d.svc.Policy()
		since := now
		if r.StopFailingSince != nil {
			since = *r.StopFailingSince
		}
		failing, err := reach.Since(ctx, tx, since, now)
		if err != nil {
			return err
		}
		unreachable := errors.Is(stopErr, ErrUnreachable)
		n, pause := r.StopFailures, p.StopBackoff
		if !unreachable {
			n++
			for i := 1; i < n && pause < p.StopBackoffMax; i++ {
				pause *= 2
			}
		}
		until := now.Add(min(pause, p.StopBackoffMax))
		at := until.UTC().Format("2006-01-02 15:04:05")
		word := "attempts"
		if n == 1 {
			word = "attempt"
		}
		reason := &WaitReason{Code: WaitKagentUnavailable, Since: since, Until: &until, Details: refusalDetails(n, last)}
		switch {
		case failing >= p.StopGiveUp:
			reason.Code = WaitStopNotConfirmed
			reason.Message = fmt.Sprintf("Stop not confirmed: stopping the session has failed for %s (%d stop %s, last error: %s). The session may still be running, so the run keeps its slot until the agent platform says that the session is gone or its turn is over, or until an admin releases the run; the next try is at %s UTC",
				failing.Round(time.Second), n, word, last, at)
		case unreachable:
			reason.Message = fmt.Sprintf("The agent platform does not answer, so the session could not be stopped (last error: %s). The session may still be running, so the run and its slot stay held; the next try is at %s UTC", last, at)
		default:
			reason.Message = fmt.Sprintf("Stopping the session failed (%d stop %s, last error: %s). The session may still be running, so the run and its slot stay held; the next try is at %s UTC", n, word, last, at)
		}
		stopped, err := store.One[Run](ctx, tx, `UPDATE runs SET stop_failures = $2, stop_retry_until = $3, last_stop_error = $4, wait_reason = $5,
			stop_failing_since = $6, lease_until = CASE WHEN state = 'starting' THEN $3 ELSE lease_until END, updated_at = $7 WHERE id = $1 RETURNING `+runCols,
			id, n, until, last, jsonArg(reason), since, now)
		if err != nil {
			return err
		}
		return runEvent(ctx, tx, "run.updated", stopped, store.System)
	})
	if err == nil {
		slog.Error("stop session of cancelled run", "run", id, "err", last)
	}
	return err
}

// endUnclear ends a start that stayed unclear for too long. When the last send found the session,
// it is stopped first; a stop that fails keeps the run starting until it works. A run with a cancel
// request ends cancelled, any other failed with the cause unknown.
func (d *Dispatcher) endUnclear(ctx context.Context, c claim, res *StepResult, found *Started, message string) error {
	if found != nil {
		if err := d.stop(ctx, c.run, found.SessionID); err != nil {
			return d.stopFailed(ctx, c.run.ID, err)
		}
	}
	return d.settle(ctx, c, res, func(tx pgx.Tx, r Run, now time.Time) error {
		if r.CancelRequestedAt != nil {
			return d.cancelNow(ctx, tx, r, "cancelled on request; "+message, now)
		}
		return d.failStart(ctx, tx, r, Outcome{Code: "start_unclear", Cause: CauseUnknown, Message: message}, now, res)
	})
}

// resolveCancel settles a cancel request on a run that has a session: it stops the session first,
// and cancels the run only when that worked, so that the slot is freed once nobody runs there. A
// stop that fails is shown on the run and tried again after a growing pause.
func (d *Dispatcher) resolveCancel(ctx context.Context, id int64) error {
	r, err := getRun(ctx, d.svc.pool, id, false)
	if err != nil {
		return err
	}
	if r.CancelRequestedAt == nil || !r.State.Active() || r.State == StateStarting {
		return nil
	}
	now, err := d.svc.now(ctx, d.svc.pool)
	if err != nil {
		return err
	}
	if r.StopRetryUntil != nil && r.StopRetryUntil.After(now) {
		return nil
	}
	if r.SessionID != "" {
		if err := d.stop(ctx, r, r.SessionID); err != nil {
			return d.stopFailed(ctx, id, err)
		}
	}
	return store.InTx(ctx, d.svc.pool, func(tx pgx.Tx) error {
		now, err := d.svc.now(ctx, tx)
		if err != nil {
			return err
		}
		cur, err := getRun(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if cur.CancelRequestedAt == nil || !cur.State.Active() || cur.State == StateStarting {
			return nil
		}
		return d.cancelNow(ctx, tx, cur, "cancelled on request; the session was stopped", now)
	})
}

// settle runs f in a transaction that first checks that the run is still starting under this
// dispatcher's lease. When another dispatcher took the lease, nothing is written.
func (d *Dispatcher) settle(ctx context.Context, c claim, res *StepResult, f func(pgx.Tx, Run, time.Time) error) error {
	err := store.InTx(ctx, d.svc.pool, func(tx pgx.Tx) error {
		now, err := d.svc.now(ctx, tx)
		if err != nil {
			return err
		}
		r, err := store.One[Run](ctx, tx, "SELECT "+runCols+" FROM runs WHERE id = $1 AND state = 'starting' AND lease_owner = $2 FOR UPDATE", c.run.ID, d.owner)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLeaseLost
		}
		if err != nil {
			return err
		}
		return f(tx, r, now)
	})
	if errors.Is(err, ErrLeaseLost) {
		res.LeaseLost++
		return nil
	}
	return err
}

// record stores a start that worked and counts the run once against its quota.
func (d *Dispatcher) record(ctx context.Context, tx pgx.Tx, r Run, c claim, s Started, now time.Time, res *StepResult) error {
	if _, err := tx.Exec(ctx, `UPDATE run_attempts SET state = 'started', session_id = $3, turn_id = $4, started_at = $5 WHERE run_id = $1 AND number = $2`,
		r.ID, c.attempt, s.SessionID, s.TurnID, now); err != nil {
		return err
	}
	if r.GroupKey != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO quotas (run_id, agent, group_key, started_at) VALUES ($1, $2, $3, $4) ON CONFLICT (run_id) DO NOTHING`,
			r.ID, r.Agent, r.GroupKey, now); err != nil {
			return err
		}
	}
	started, err := store.One[Run](ctx, tx, `UPDATE runs SET state = 'running', session_id = $2, started_at = COALESCE(started_at, $3), slot_until = $4,
		lease_owner = '', lease_until = NULL, wait_reason = NULL, continue_message = '', refusals = 0, last_refusal = '', updated_at = $3 WHERE id = $1 RETURNING `+runCols,
		r.ID, s.SessionID, now, now.Add(d.svc.Policy().SlotGrace))
	if err != nil {
		return err
	}
	res.Started++
	if err := runEvent(ctx, tx, "run.updated", started, store.System); err != nil {
		return err
	}
	return nil
}

// requeue puts a run whose start was refused back in the queue. The message was not accepted, so
// the attempt is taken back and the same id is used by the next one. A run that was cancelled in
// the meantime is cancelled instead.
func (d *Dispatcher) requeue(ctx context.Context, tx pgx.Tx, r Run, c claim, w WaitReason, after time.Duration, refusals int, last string, now time.Time, res *StepResult) error {
	if r.CancelRequestedAt != nil {
		return d.cancelNow(ctx, tx, r, "cancelled before the start was accepted", now)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM run_attempts WHERE run_id = $1 AND number = $2", r.ID, c.attempt); err != nil {
		return err
	}
	until := now.Add(after)
	w.Since, w.Until = now, &until
	queued, err := store.One[Run](ctx, tx, `UPDATE runs SET state = 'queued', attempt = $2, pool = '', lease_owner = '', lease_until = NULL,
		retry_until = $3, retry_code = $4, wait_reason = $5, refusals = $6, last_refusal = $7, updated_at = $8 WHERE id = $1 RETURNING `+runCols,
		r.ID, c.attempt-1, until, string(w.Code), jsonArg(&w), refusals, last, now)
	if err != nil {
		return err
	}
	res.Refused++
	return runEvent(ctx, tx, "run.updated", queued, store.System)
}

// failStart ends a run whose start can never work.
func (d *Dispatcher) failStart(ctx context.Context, tx pgx.Tx, r Run, o Outcome, now time.Time, res *StepResult) error {
	if err := finish(ctx, tx, r.ID, StateFailed, o, now); err != nil {
		return err
	}
	failed, err := getRun(ctx, tx, r.ID, false)
	if err != nil {
		return err
	}
	res.Failed++
	return runEvent(ctx, tx, "run.updated", failed, store.System)
}
