package sessions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

// Watcher follows the runs that hold a session. For each it subscribes to the running turn (and
// polls when the stream fails), stores the items, keeps the session's state and activity, notices a
// crash or a silence and drives the recovery that queue.Recover decides.
type Watcher struct {
	s     *Service
	owner string

	mu        sync.Mutex
	following map[int64]bool
	// unreachable is when kagent first failed to answer about a run, until it answers again.
	unreachable map[int64]time.Time
}

// NewWatcher returns the watcher of the service's sessions.
func (s *Service) NewWatcher() *Watcher {
	return &Watcher{s: s, owner: "watcher/" + uuid.NewString(), following: map[int64]bool{}, unreachable: map[int64]time.Time{}}
}

// syncEvery is how many rounds pass between two reads of the session list of kagent.
const syncEvery = 12

var watcherActor = store.Actor{Subject: "watcher", Name: "session watcher", Kind: "system"}

// Run watches until ctx ends. A round starts a follower for each active run that has none, and
// every syncEvery rounds reads the sessions kagent has that were started elsewhere.
func (w *Watcher) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	defer wg.Wait()
	for round := 0; ; round++ {
		if err := w.round(ctx, round, &wg); err != nil && ctx.Err() == nil {
			slog.Error("watcher round", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(w.s.o.Poll):
		}
	}
}

func (w *Watcher) round(ctx context.Context, round int, wg *sync.WaitGroup) error {
	if err := store.Beat(ctx, w.s.o.Pool, "watcher", w.owner); err != nil {
		return err
	}
	ids, err := store.Many[struct {
		ID int64 `db:"id"`
	}](ctx, w.s.o.Pool, "SELECT id FROM runs WHERE state IN ('running', 'waiting_approval', 'waiting_input', 'recovering') AND session_id <> '' ORDER BY id")
	if err != nil {
		return err
	}
	for _, r := range ids {
		w.mu.Lock()
		busy := w.following[r.ID]
		w.following[r.ID] = true
		w.mu.Unlock()
		if busy {
			continue
		}
		wg.Go(func() {
			defer func() {
				w.mu.Lock()
				delete(w.following, r.ID)
				w.mu.Unlock()
			}()
			w.follow(ctx, r.ID)
		})
	}
	if round%syncEvery == 0 {
		if err := w.s.SyncKagent(ctx); err != nil {
			return fmt.Errorf("sync sessions: %w", err)
		}
	}
	return nil
}

func pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// follow looks after one run until it is no longer active.
func (w *Watcher) follow(ctx context.Context, id int64) {
	for ctx.Err() == nil {
		run, err := w.s.o.Queue.Get(ctx, id)
		if err != nil {
			slog.Error("watcher: reading run", "run", id, "err", err)
			pause(ctx, w.s.o.Poll)
			continue
		}
		if !run.State.Active() {
			return
		}
		var step error
		switch run.State {
		case queue.StateRunning:
			step = w.watchTurn(ctx, run)
		case queue.StateWaitingInput, queue.StateWaitingApproval:
			step = w.pollWaiting(ctx, run)
		case queue.StateRecovering:
			step = w.recoverSide(ctx, run)
		}
		if step != nil && ctx.Err() == nil {
			slog.Warn("watcher", "run", id, "err", w.s.o.Mask(step.Error()))
		}
		if !pause(ctx, w.s.o.Poll/5) {
			return
		}
	}
}

func (w *Watcher) turnOf(ctx context.Context, run queue.Run) (string, error) {
	var turn string
	err := w.s.o.Pool.QueryRow(ctx, "SELECT turn_id FROM run_attempts WHERE run_id = $1 AND state = 'started' ORDER BY number DESC LIMIT 1", run.ID).Scan(&turn)
	return turn, err
}

// ensure makes the session row of a run, with its place in the tree.
func (w *Watcher) ensure(ctx context.Context, run queue.Run) error {
	ks, err := w.s.o.Kagent.GetSession(ctx, run.SessionID)
	name := run.Title
	created := time.Now()
	if err == nil {
		if ks.Name != "" {
			name = ks.Name
		}
		created = ks.CreatedAt
	}
	return store.InTx(ctx, w.s.o.Pool, func(tx pgx.Tx) error {
		parent, root := (*string)(nil), run.SessionID
		if run.ParentSessionID != "" {
			var pr string
			if err := tx.QueryRow(ctx, "SELECT root_session_id FROM sessions WHERE id = $1", run.ParentSessionID).Scan(&pr); err == nil {
				parent, root = &run.ParentSessionID, pr
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO sessions (id, name, agent, state, run_id, parent_session_id, root_session_id, project, creator, created_at, last_activity_at, origin)
			VALUES ($1, $2, $3, 'working', $4, $5, $6, $7, $8, $9, now(), 'console') ON CONFLICT (id) DO NOTHING`,
			run.SessionID, w.s.o.Mask(name), run.Agent, run.ID, parent, root, run.Project, creatorJSON(creatorOfRun(run)), created)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			_, err := tx.Exec(ctx, "UPDATE sessions SET run_id = $2, project = CASE WHEN project = '' THEN $3 ELSE project END WHERE id = $1 AND run_id IS DISTINCT FROM $2", run.SessionID, run.ID, run.Project)
			return err
		}
		r, err := getRow(ctx, tx, run.SessionID)
		if err != nil {
			return err
		}
		return w.s.emit(ctx, tx, "session.created", r, watcherActor)
	})
}

func creatorOfRun(run queue.Run) contract.Actor {
	kind := ops.ActorPerson
	if run.Source == "webhook" || run.Source == "schedule" {
		kind = ops.ActorSystem
	}
	return contract.Actor{Subject: run.CreatedBy, Name: run.CreatedBy, Kind: kind}
}

// setState moves the session to a state, with the event when it changed, and clears the activity
// unless the session is working.
func (w *Watcher) setState(ctx context.Context, id string, state contract.SessionState, cause contract.Cause) error {
	return store.InTx(ctx, w.s.o.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE sessions SET state = $2, cause = $3, updated_at = now(), last_activity_at = now(),
			current_activity = CASE WHEN $2 = 'working' THEN current_activity ELSE NULL END
			WHERE id = $1 AND (state <> $2 OR cause <> $3)`, id, string(state), string(cause))
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		r, err := getRow(ctx, tx, id)
		if err != nil {
			return err
		}
		return w.s.emit(ctx, tx, "session.updated", r, watcherActor)
	})
}

func (w *Watcher) touch(ctx context.Context, id string, act *contract.Activity) {
	_, err := w.s.o.Pool.Exec(ctx, `UPDATE sessions SET last_activity_at = now(), updated_at = now(),
		current_activity = COALESCE($2::jsonb, current_activity) WHERE id = $1`, id, jsonOrNil(act))
	if err == nil {
		notify(ctx, w.s.o.Pool, id)
	}
}

// storeItems writes the items under the lock of the session row: a new item gets the next seq, one
// already stored is updated in place and keeps its seq.
func (w *Watcher) storeItems(ctx context.Context, session string, items []transcript.Item) error {
	if len(items) == 0 {
		return nil
	}
	err := store.InTx(ctx, w.s.o.Pool, func(tx pgx.Tx) error {
		var next int64
		if err := tx.QueryRow(ctx, "SELECT next_seq FROM sessions WHERE id = $1 FOR UPDATE", session).Scan(&next); err != nil {
			return err
		}
		for _, it := range items {
			var tool any
			if t := toolOf(it.Tool); t != nil {
				tool = t
			}
			tag, err := tx.Exec(ctx, `UPDATE session_items SET text = $3, tool = $4, truncated = $5 WHERE session_id = $1 AND item_id = $2
				AND (text IS DISTINCT FROM $3 OR tool IS DISTINCT FROM $4::jsonb OR truncated <> $5)`, session, it.ID, it.Text, tool, it.Truncated)
			if err != nil {
				return err
			}
			var exists bool
			if tag.RowsAffected() == 0 {
				if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM session_items WHERE session_id = $1 AND item_id = $2)", session, it.ID).Scan(&exists); err != nil {
					return err
				}
			}
			if tag.RowsAffected() > 0 || exists {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO session_items (session_id, item_id, seq, turn_id, at, role, kind, text, tool, truncated)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, session, it.ID, next, it.TurnID, it.At, string(it.Role), string(it.Kind), it.Text, tool, it.Truncated); err != nil {
				return err
			}
			next++
		}
		_, err := tx.Exec(ctx, "UPDATE sessions SET next_seq = $2, last_activity_at = now(), updated_at = now() WHERE id = $1", session, next)
		return err
	})
	if err == nil {
		notify(ctx, w.s.o.Pool, session)
	}
	return err
}

// turnState is what a watch of one turn keeps: the latest version of each item, in order, and what
// was stored already. The last item of a turn that works can still grow, so it is held back.
type turnState struct {
	stream *transcript.Stream
	order  []string
	latest map[string]transcript.Item
	stored map[string]transcript.Item
	acted  string
}

func newTurnState() *turnState {
	return &turnState{stream: transcript.NewStream(transcript.Options{}), latest: map[string]transcript.Item{}, stored: map[string]transcript.Item{}}
}

func (t *turnState) add(items []transcript.Item) {
	for _, it := range items {
		if _, ok := t.latest[it.ID]; !ok {
			t.order = append(t.order, it.ID)
		}
		t.latest[it.ID] = it
	}
}

// pending lists what is not stored yet or changed since; unless final, the last item is held back
// when it is text that may still grow.
func (t *turnState) pending(final bool) []transcript.Item {
	var out []transcript.Item
	for i, id := range t.order {
		it := t.latest[id]
		if !final && i == len(t.order)-1 && it.Role == transcript.RoleAgent && (it.Kind == transcript.KindText || it.Kind == transcript.KindThought) {
			continue
		}
		if old, ok := t.stored[id]; ok && old.Text == it.Text && sameTool(old.Tool, it.Tool) && old.Truncated == it.Truncated {
			continue
		}
		out = append(out, it)
	}
	return out
}

func sameTool(a, b *transcript.Tool) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (t *turnState) last() (transcript.Item, bool) {
	if len(t.order) == 0 {
		return transcript.Item{}, false
	}
	return t.latest[t.order[len(t.order)-1]], true
}

func (w *Watcher) flush(ctx context.Context, session string, t *turnState, final bool) error {
	items := t.pending(final)
	if err := w.storeItems(ctx, session, items); err != nil {
		return err
	}
	for _, it := range items {
		t.stored[it.ID] = it
	}
	var act *contract.Activity
	if last, ok := t.last(); ok && !final {
		if a := activityOf(last); a.Text != t.acted {
			act, t.acted = a, a.Text
		}
	}
	w.touch(ctx, session, act)
	return nil
}

// watchTurn follows the running turn of the run until it ends, waits for a person, or the run needs
// recovery. It returns after one of those, or when the stream fails and a poll has settled what it can.
func (w *Watcher) watchTurn(ctx context.Context, run queue.Run) error {
	if err := w.ensure(ctx, run); err != nil {
		return err
	}
	turnID, err := w.turnOf(ctx, run)
	if err != nil {
		return fmt.Errorf("no started attempt: %w", err)
	}
	if err := w.setState(ctx, run.SessionID, contract.SessionWorking, ""); err != nil {
		return err
	}
	ts := newTurnState()
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type streamed struct {
		ev  a2a.Event
		err error
	}
	feed := make(chan streamed)
	go func() {
		defer close(feed)
		for ev, err := range w.s.o.Kagent.Subscribe(sctx, run.SessionID, turnID) {
			select {
			case feed <- streamed{ev, err}:
			case <-sctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	tick := time.NewTicker(w.s.o.Poll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok := <-feed:
			if ok && ev.err == nil {
				ts.add(ts.stream.Add(ev.ev))
				if err := w.flush(ctx, run.SessionID, ts, false); err != nil {
					return err
				}
				continue
			}
			// The stream ended, or failed: the stored task says what became of the turn.
			ts.add(ts.stream.Flush())
			if done, err := w.settle(ctx, run, turnID, ts); done || err != nil {
				return err
			}
			if !pause(ctx, w.s.o.Poll) {
				return ctx.Err()
			}
			return nil // the turn works on: the follower looks again and subscribes anew
		case <-tick.C:
			if recovering, err := w.health(ctx, run, nil); recovering || err != nil {
				return err
			}
		}
	}
}

// settle reads the turn as kagent stored it, stores its items, and moves the run on when the turn
// is over or waits. done is true when the watch of the turn is over.
func (w *Watcher) settle(ctx context.Context, run queue.Run, turnID string, ts *turnState) (done bool, err error) {
	turn, err := w.s.o.Kagent.GetTurn(ctx, run.SessionID, turnID)
	if err != nil {
		// Gone, or not answering: health decides whether the run is recovered now or later.
		recovering, herr := w.health(ctx, run, err)
		if herr != nil {
			return false, herr
		}
		if recovering {
			return true, nil
		}
		return false, err
	}
	w.answered(run.ID)
	ts.add(transcript.FromTask(turn.Task, transcript.Options{}))
	quiet := turn.State.Ended() || turn.State == kagent.StateInputRequired
	if err := w.flush(ctx, run.SessionID, ts, quiet); err != nil {
		return false, err
	}
	actor := watcherActor
	end := func(to queue.State, o *queue.Outcome, session contract.SessionState, cause contract.Cause) (bool, error) {
		_, terr := w.s.o.Queue.Transition(ctx, actor, run.ID, to, o)
		if terr != nil && !errors.Is(terr, queue.ErrConflict) {
			return false, terr
		}
		return true, w.setState(ctx, run.SessionID, session, cause)
	}
	msg := w.s.o.Mask(turn.Message)
	switch turn.State {
	case kagent.StateCompleted:
		return end(queue.StateSucceeded, nil, contract.SessionIdle, "")
	case kagent.StateFailed, kagent.StateRejected:
		if msg == "" {
			msg = "the turn " + string(turn.State)
		}
		return end(queue.StateFailed, &queue.Outcome{Code: "turn_" + string(turn.State), Message: msg, Cause: queue.CauseUnknown}, contract.SessionFailed, contract.CauseUnknown)
	case kagent.StateCanceled:
		if run.CancelRequestedAt != nil {
			return true, nil // the dispatcher stops the session and cancels the run
		}
		return end(queue.StateFailed, &queue.Outcome{Code: "turn_canceled", Message: "the turn was cancelled outside the console", Cause: queue.CauseUnknown}, contract.SessionIdle, "")
	case kagent.StateInputRequired:
		to, state := queue.StateWaitingInput, contract.SessionWaitingInput
		if turn.Ask != nil && turn.Ask.Kind == kagent.AskApproval {
			to, state = queue.StateWaitingApproval, contract.SessionWaitingApproval
		}
		if _, terr := w.s.o.Queue.Transition(ctx, actor, run.ID, to, nil); terr != nil && !errors.Is(terr, queue.ErrConflict) {
			return false, terr
		}
		return true, w.setState(ctx, run.SessionID, state, "")
	}
	return false, nil
}

// pollWaiting looks at a run that waits for a person: when the turn is no longer waiting, the
// answer was given, and the run works again.
func (w *Watcher) pollWaiting(ctx context.Context, run queue.Run) error {
	turnID, err := w.turnOf(ctx, run)
	if err != nil {
		return err
	}
	turn, err := w.s.o.Kagent.GetTurn(ctx, run.SessionID, turnID)
	if err != nil {
		// A session that is gone, or a platform that has not answered for the policy's time, ends
		// the wait: a person cannot answer a question nobody can receive.
		if _, herr := w.health(ctx, run, err); herr != nil {
			return herr
		}
		return err
	}
	w.answered(run.ID)
	if turn.State == kagent.StateInputRequired {
		return nil
	}
	if turn.State.Ended() {
		_, err := w.settle(ctx, run, turnID, newTurnState())
		return err
	}
	if _, err := w.s.o.Queue.Transition(ctx, watcherActor, run.ID, queue.StateRunning, nil); err != nil && !errors.Is(err, queue.ErrConflict) {
		return err
	}
	return w.setState(ctx, run.SessionID, contract.SessionWorking, "")
}

// health looks at a running session on the poll: a crashed or missing runtime, or a silence longer
// than the policy allows, goes to queue.Recover. It returns true when the run is recovering now.
func (w *Watcher) health(ctx context.Context, run queue.Run, seen error) (bool, error) {
	ks, err := w.s.o.Kagent.GetSession(ctx, run.SessionID)
	if seen != nil && err == nil {
		err = seen
	}
	gone := errors.Is(err, kagent.ErrSessionGone)
	unreachable := false
	if err != nil && !gone {
		// kagent does not answer: that is not the session's silence, until it has not answered for
		// as long as silence is allowed. Then nothing may hold the run any longer.
		now, nerr := w.s.o.Clock.Now(ctx, w.s.o.Pool)
		if nerr != nil {
			return false, nerr
		}
		since := w.markUnreachable(run.ID, now)
		if now.Sub(since) < w.s.o.Queue.Policy().Recovery.SilentAfter {
			return false, nil
		}
		unreachable = true
	} else {
		w.answered(run.ID)
	}
	var last time.Time
	if err := w.s.o.Pool.QueryRow(ctx, "SELECT last_activity_at FROM sessions WHERE id = $1", run.SessionID).Scan(&last); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	now, err := w.s.o.Clock.Now(ctx, w.s.o.Pool)
	if err != nil {
		return false, err
	}
	policy := w.s.o.Queue.Policy().Recovery
	crashed := !gone && !unreachable && ks.State == kagent.RuntimeFailed
	if !gone && !crashed && !unreachable && now.Sub(last) < policy.SilentAfter {
		return false, nil
	}
	in := queue.RecoverInput{LastActivity: last, Actor: queue.ActorUnknown, LastTool: w.lastTool(ctx, run.SessionID), Unreachable: unreachable}
	switch {
	case gone:
		in.Actor = queue.ActorGone
	case unreachable:
	default:
		ai, aerr := w.s.o.Kagent.ActorOfSession(ctx, run.SessionID, "")
		switch {
		case aerr == nil && ai.State == kagent.ActorCrashed:
			in.Actor, in.CrashMessage = queue.ActorCrashed, ai.CrashMessage
		case aerr == nil:
			in.Actor = queue.ActorAlive
		case errors.Is(aerr, kagent.ErrSessionGone):
			in.Actor = queue.ActorGone
		case crashed:
			in.Actor, in.CrashMessage = queue.ActorCrashed, ks.FailureMessage
		}
	}
	dec, err := w.s.o.Queue.Recover(ctx, watcherActor, run.ID, in)
	if err != nil {
		if errors.Is(err, queue.ErrConflict) {
			return false, nil
		}
		return false, err
	}
	switch dec.Action {
	case queue.ActionNone:
		return false, nil
	case queue.ActionGiveUp:
		return true, w.setState(ctx, run.SessionID, contract.SessionCrashed, contract.Cause(dec.Cause))
	}
	state := contract.SessionStalled
	if dec.Cause != queue.CauseSilent && dec.Cause != queue.CauseUnknown {
		state = contract.SessionCrashed
	}
	return true, w.setState(ctx, run.SessionID, state, contract.Cause(dec.Cause))
}

func (w *Watcher) markUnreachable(id int64, now time.Time) time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	since, ok := w.unreachable[id]
	if !ok {
		since = now
		w.unreachable[id] = since
	}
	return since
}

func (w *Watcher) answered(id int64) {
	w.mu.Lock()
	delete(w.unreachable, id)
	w.mu.Unlock()
}

// lastTool is the last tool call of the session as a line for the continue message.
func (w *Watcher) lastTool(ctx context.Context, session string) string {
	var tool *contract.ToolCall
	if err := w.s.o.Pool.QueryRow(ctx, "SELECT tool FROM session_items WHERE session_id = $1 AND kind = 'tool_call' ORDER BY seq DESC LIMIT 1", session).Scan(&tool); err != nil || tool == nil {
		return ""
	}
	return strings.TrimSpace(tool.Name + " " + fmt.Sprint(tool.Input))
}

const recoverTimeout = 2 * time.Minute

// recoverSide does what the recovery decided: revert the crashed session, or cancel its silent
// turn, and puts the run back in the queue to continue. A try that fails is counted by the queue,
// which spaces the tries and in the end fails the run with the cause and the error.
func (w *Watcher) recoverSide(ctx context.Context, run queue.Run) error {
	if run.Recovery == nil {
		return nil
	}
	if next := run.Recovery.NextTry; next != nil {
		now, err := w.s.o.Clock.Now(ctx, w.s.o.Pool)
		if err != nil {
			return err
		}
		if now.Before(*next) {
			return nil
		}
	}
	rctx, cancel := context.WithTimeout(ctx, recoverTimeout)
	defer cancel()
	if err := store.CheckEpoch(rctx, w.s.o.Pool); err != nil {
		return err // a replica that lost the lead must not revert or cancel anything
	}
	var err error
	switch run.Recovery.Action {
	case queue.ActionRevertAndContinue:
		_, err = w.s.o.Kagent.RevertSession(rctx, run.SessionID)
		if errors.Is(err, kagent.ErrSessionGone) || errors.Is(err, kagent.ErrInvalid) {
			err = nil // nothing to revert: the continue says what is left
		}
	case queue.ActionCancelAndContinue:
		_, err = w.s.o.Kagent.CancelOpenTurns(rctx, run.SessionID)
		if errors.Is(err, kagent.ErrSessionGone) {
			err = nil
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		gaveUp, ferr := w.s.o.Queue.RecoverFailed(ctx, watcherActor, run.ID, err)
		if ferr != nil && !errors.Is(ferr, queue.ErrConflict) {
			return ferr
		}
		if gaveUp {
			return w.setState(ctx, run.SessionID, contract.SessionFailed, contract.Cause(run.Recovery.Cause))
		}
		return nil
	}
	if _, err := w.s.o.Queue.Recovered(ctx, watcherActor, run.ID); err != nil && !errors.Is(err, queue.ErrConflict) {
		return err
	}
	return w.setState(ctx, run.SessionID, contract.SessionWorking, "")
}
