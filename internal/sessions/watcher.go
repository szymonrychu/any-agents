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
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/reach"
	"github.com/szymonrychu/any-agents/internal/runs"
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
}

// follower is what the watch of one run keeps between two looks. It ends with the run.
type follower struct {
	// failing is since when kagent answers with errors about this session while it answers about
	// others; nil while it answers about it.
	failing *time.Time
	// tail is the text at the end of the turn that is not stored yet because it still grows.
	tail string
}

// NewWatcher returns the watcher of the service's sessions.
func (s *Service) NewWatcher() *Watcher {
	return &Watcher{s: s, owner: "watcher/" + uuid.NewString(), following: map[int64]bool{}}
}

// syncEvery is how many rounds pass between two reads of the session list of kagent.
const syncEvery = 12

var watcherActor = store.Actor{Subject: "watcher", Name: "session watcher", Kind: "system"}

// Run watches until ctx ends. A round starts a follower for each active run that has none, and
// every syncEvery rounds reads the sessions kagent has that were started elsewhere; every other
// round follows the turns of those.
func (w *Watcher) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	defer wg.Wait()
	if err := w.putRight(ctx); err != nil && ctx.Err() == nil {
		slog.Error("watcher: putting the sessions right", "err", err)
	}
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
		return nil
	}
	return w.s.followChats(ctx, false)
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

// follow looks after one run until it is no longer active. While kagent is out of reach it leaves the
// run as it is; the first thing after an outage is a look at what became of the session.
func (w *Watcher) follow(ctx context.Context, id int64) {
	f := &follower{}
	for ctx.Err() == nil {
		run, err := w.s.o.Queue.Get(ctx, id)
		if err != nil {
			slog.Error("watcher: reading run", "run", id, "err", err)
			pause(ctx, w.s.o.Poll)
			continue
		}
		if !run.State.Active() {
			w.stoppedBeforeRead(ctx, run)
			return
		}
		if w.s.o.Reach.Down() {
			pause(ctx, w.s.o.Poll)
			continue
		}
		var step error
		switch run.State {
		case queue.StateRunning:
			step = w.watchTurn(ctx, run, f)
		case queue.StateWaitingInput, queue.StateWaitingApproval:
			step = w.pollWaiting(ctx, run, f)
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

// putRight gives a session that shows work whose last run has ended the state that belongs to that end:
// a run cancelled outside the watcher, or a stop of the service between two writes, leaves it so.
func (w *Watcher) putRight(ctx context.Context) error {
	rows, err := store.Many[struct {
		ID      string         `db:"id"`
		State   string         `db:"state"`
		Outcome *queue.Outcome `db:"outcome"`
	}](ctx, w.s.o.Pool, `SELECT s.id, r.state, r.outcome FROM sessions s
		JOIN LATERAL (SELECT state, outcome FROM runs x WHERE x.session_id = s.id AND EXISTS (SELECT 1 FROM run_attempts a WHERE a.run_id = x.id) ORDER BY x.id DESC LIMIT 1) r ON true
		WHERE s.state IN ('working', 'waiting_input', 'waiting_approval') AND r.state IN ('succeeded', 'failed', 'cancelled')
			AND NOT EXISTS (SELECT 1 FROM runs y WHERE y.session_id = s.id AND y.state NOT IN ('succeeded', 'failed', 'cancelled', 'held', 'queued'))`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		state, cause := contract.SessionIdle, contract.Cause("")
		switch {
		case r.State == string(queue.StateCancelled):
			if err = w.closeOpenCalls(ctx, r.ID); err != nil {
				return err
			}
			cause = contract.CauseStopped
		case r.State == string(queue.StateFailed) && r.Outcome != nil:
			state, cause = endOfFailedRun(*r.Outcome)
		}
		if err = w.setState(ctx, r.ID, state, cause); err != nil {
			return err
		}
	}
	return nil
}

// endOfFailedRun is the state of a session whose run failed with the outcome.
func endOfFailedRun(o queue.Outcome) (contract.SessionState, contract.Cause) {
	switch o.Code {
	case "turn_canceled":
		return contract.SessionIdle, ""
	case "gave_up":
		return contract.SessionCrashed, contract.Cause(o.Cause)
	}
	return contract.SessionFailed, contract.Cause(o.Cause)
}

// stoppedBeforeRead marks the session of a run that the dispatcher cancelled before the watcher read the
// canceled turn: it says it was stopped, and its open calls end, unless another run works on it already.
func (w *Watcher) stoppedBeforeRead(ctx context.Context, run queue.Run) {
	if run.State != queue.StateCancelled || run.CancelRequestedAt == nil || run.SessionID == "" {
		return
	}
	active, err := w.s.activeRunOf(ctx, w.s.o.Pool, run.SessionID)
	if err == nil && active == 0 {
		err = w.closeOpenCalls(ctx, run.SessionID)
	}
	if err == nil && active == 0 {
		err = w.setState(ctx, run.SessionID, contract.SessionIdle, contract.CauseStopped)
	}
	if err != nil && ctx.Err() == nil {
		slog.Warn("watcher: marking a stopped session", "run", run.ID, "err", w.s.o.Mask(err.Error()))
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
	project := w.s.projectID(run.Agent)
	if run.ProjectID != "" {
		project = &run.ProjectID
	}
	return store.InTx(ctx, w.s.o.Pool, func(tx pgx.Tx) error {
		parent, root := (*string)(nil), run.SessionID
		if run.ParentSessionID != "" {
			var pr string
			if err := tx.QueryRow(ctx, "SELECT root_session_id FROM sessions WHERE id = $1", run.ParentSessionID).Scan(&pr); err == nil {
				parent, root = &run.ParentSessionID, pr
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO sessions (id, name, agent, state, run_id, parent_session_id, root_session_id, project, creator, created_at, last_activity_at, origin, project_id)
			VALUES ($1, $2, $3, 'working', $4, $5, $6, $7, $8, $9, now(), 'console', $10) ON CONFLICT (id) DO NOTHING`,
			run.SessionID, w.s.o.Mask(name), run.Agent, run.ID, parent, root, run.Project, creatorJSON(runs.ActorOfSubject(run.CreatedBy)), created, project)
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

// setState moves the session to a state, with the event when it changed, and clears the activity
// unless the session is working.
func (w *Watcher) setState(ctx context.Context, id string, state contract.SessionState, cause contract.Cause) error {
	return store.InTx(ctx, w.s.o.Pool, func(tx pgx.Tx) error { return w.setStateIn(ctx, tx, id, state, cause) })
}

func (w *Watcher) setStateIn(ctx context.Context, tx pgx.Tx, id string, state contract.SessionState, cause contract.Cause) error {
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
	if err := w.s.emit(ctx, tx, "session.updated", r, watcherActor); err != nil {
		return err
	}
	return w.s.unarchiveTree(ctx, tx, id)
}

// sessionAs is the part of a change of a run that sets the state of its session in the same transaction.
func (w *Watcher) sessionAs(id string, state contract.SessionState, cause contract.Cause) queue.Also {
	return func(ctx context.Context, tx pgx.Tx, _ queue.Run) error {
		return w.setStateIn(ctx, tx, id, state, cause)
	}
}

// touch records that the session did something just now.
func (w *Watcher) touch(ctx context.Context, id string, act *contract.Activity) error {
	err := store.InTx(ctx, w.s.o.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sessions SET last_activity_at = now(), updated_at = now(),
			current_activity = COALESCE($2::jsonb, current_activity) WHERE id = $1`, id, jsonOrNil(act))
		if err != nil {
			return err
		}
		return w.s.unarchiveTree(ctx, tx, id)
	})
	if err == nil {
		notify(ctx, w.s.o.Pool, id)
	}
	return err
}

// storeItems writes the items under the lock of the session row: a new item gets the next seq, one
// already stored is updated in place and keeps its seq. Only an item that is new or changed is
// activity of the session: reading the same turn again, after a lost stream or an outage, is not.
func (w *Watcher) storeItems(ctx context.Context, session string, items []transcript.Item) error {
	return w.s.putItems(ctx, session, items, true)
}

func (s *Service) putItems(ctx context.Context, session string, items []transcript.Item, bump bool) error {
	if len(items) == 0 {
		return nil
	}
	err := store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error { return s.putIn(ctx, tx, session, items, bump) })
	if err == nil {
		notify(ctx, s.o.Pool, session)
	}
	return err
}

// putIn stores in tx; without bump the items are not activity of the session
func (s *Service) putIn(ctx context.Context, tx pgx.Tx, session string, items []transcript.Item, bump bool) error {
	var next int64
	if err := tx.QueryRow(ctx, "SELECT next_seq FROM sessions WHERE id = $1 FOR UPDATE", session).Scan(&next); err != nil {
		return err
	}
	changed := false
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
		changed = changed || tag.RowsAffected() > 0 || !exists
		if tag.RowsAffected() > 0 || exists {
			continue
		}
		var at any // kagent gave no time: the item is dated when the service first saw it
		if !it.At.IsZero() {
			at = it.At
		}
		if _, err := tx.Exec(ctx, `INSERT INTO session_items (session_id, item_id, seq, turn_id, at, role, kind, text, tool, truncated)
			VALUES ($1, $2, $3, $4, COALESCE($5::timestamptz, now()), $6, $7, $8, $9, $10)`, session, it.ID, next, it.TurnID, at, string(it.Role), string(it.Kind), it.Text, tool, it.Truncated); err != nil {
			return err
		}
		next++
	}
	if !changed {
		return nil
	}
	if _, err := tx.Exec(ctx, "UPDATE sessions SET next_seq = $2, last_activity_at = CASE WHEN $3 THEN now() ELSE last_activity_at END, updated_at = now() WHERE id = $1", session, next, bump); err != nil || !bump {
		return err
	}
	return s.unarchiveTree(ctx, tx, session)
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
		if !final && i == len(t.order)-1 && held(it) {
			continue
		}
		if old, ok := t.stored[id]; ok && old.Text == it.Text && sameTool(old.Tool, it.Tool) && old.Truncated == it.Truncated {
			continue
		}
		out = append(out, it)
	}
	return out
}

// held reports whether the item can still grow when it is the last one of a turn that works.
func held(it transcript.Item) bool {
	return it.Role == transcript.RoleAgent && (it.Kind == transcript.KindText || it.Kind == transcript.KindThought)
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

// tail is the text at the end of the turn that pending holds back.
func (t *turnState) tail() string {
	if last, ok := t.last(); ok && held(last) {
		return last.Text
	}
	return ""
}

// flush stores what the turn has brought. live says that the session sent an event just now; what is
// read again counts as activity only when there is something new in it.
func (w *Watcher) flush(ctx context.Context, session string, f *follower, t *turnState, final, live bool) error {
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
	tail := t.tail()
	live = live || tail != f.tail
	f.tail = tail
	if !live {
		return nil
	}
	return w.touch(ctx, session, act)
}

// watchTurn follows the running turn of the run until it ends, waits for a person, or the run needs
// recovery. It returns after one of those, or when the stream fails and a poll has settled what it can.
func (w *Watcher) watchTurn(ctx context.Context, run queue.Run, f *follower) error {
	if err := w.ensure(ctx, run); err != nil {
		return err
	}
	if err := w.s.fetchHistory(ctx, run.SessionID); err != nil {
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
				_, snapshot := ev.ev.(*a2a.Task) // the turn as it was, which every new stream begins with
				if err := w.flush(ctx, run.SessionID, f, ts, false, !snapshot); err != nil {
					return err
				}
				continue
			}
			// The stream ended, or failed: the stored task says what became of the turn.
			ts.add(ts.stream.Flush())
			if done, err := w.settle(ctx, run, f, turnID, ts); done || err != nil {
				return err
			}
			if !pause(ctx, w.s.o.Poll) {
				return ctx.Err()
			}
			return nil // the turn works on: the follower looks again and subscribes anew
		case <-tick.C:
			if w.s.o.Reach.Down() {
				continue
			}
			if over, err := w.health(ctx, run, f, turnID, nil); over || err != nil {
				return err
			}
		}
	}
}

// settle reads the turn as kagent stored it and moves the run on. done is true when the watch of the
// turn is over.
func (w *Watcher) settle(ctx context.Context, run queue.Run, f *follower, turnID string, ts *turnState) (done bool, err error) {
	turn, err := w.s.o.Kagent.GetTurn(ctx, run.SessionID, turnID)
	if err != nil {
		// Gone, or an error: health decides whether the run is recovered now, later or not at all.
		if over, herr := w.health(ctx, run, f, turnID, err); over || herr != nil {
			return over, herr
		}
		return false, err
	}
	return w.settled(ctx, run, f, turn, ts)
}

// settled stores the items of a turn that was read and moves the run on when the turn is over or waits.
func (w *Watcher) settled(ctx context.Context, run queue.Run, f *follower, turn kagent.Turn, ts *turnState) (done bool, err error) {
	f.failing = nil
	ts.add(transcript.FromTask(turn.Task, transcript.Options{}))
	if err := w.flush(ctx, run.SessionID, f, ts, quiet(turn), false); err != nil {
		return false, err
	}
	if err := w.recordUsage(ctx, run.SessionID, turn.ID, turn.At, turn.Task); err != nil {
		return false, err
	}
	actor := watcherActor
	end := func(to queue.State, o *queue.Outcome, session contract.SessionState, cause contract.Cause) (bool, error) {
		_, terr := w.s.o.Queue.Transition(ctx, actor, run.ID, run.Attempt, to, o, w.sessionAs(run.SessionID, session, cause))
		if errors.Is(terr, queue.ErrConflict) {
			return true, nil // the run has moved on: this turn changes nothing
		}
		return terr == nil, terr
	}
	msg := w.s.o.Mask(turn.Message)
	switch turn.State {
	case kagent.StateCompleted:
		return end(queue.StateSucceeded, nil, contract.SessionIdle, "")
	case kagent.StateFailed, kagent.StateRejected:
		if turn.State == kagent.StateFailed {
			if handled, over, err := w.recoverIfCrashed(ctx, run); handled {
				return over, err
			}
		}
		if msg == "" {
			msg = "the turn " + string(turn.State)
		}
		cause := queue.CrashCause(msg)
		if cause == queue.CauseCrashed {
			cause = queue.CauseUnknown
		}
		return end(queue.StateFailed, &queue.Outcome{Code: "turn_" + string(turn.State), Message: msg, Cause: cause}, contract.SessionFailed, contract.Cause(cause))
	case kagent.StateCanceled:
		cur, err := w.s.o.Queue.Get(ctx, run.ID)
		if err != nil {
			return false, err
		}
		if cur.CancelRequestedAt != nil && cur.Attempt == run.Attempt && cur.State != queue.StateRecovering {
			if err := w.closeOpenCalls(ctx, run.SessionID); err != nil {
				return false, err
			}
			return true, w.setState(ctx, run.SessionID, contract.SessionIdle, contract.CauseStopped)
		}
		return end(queue.StateFailed, &queue.Outcome{Code: "turn_canceled", Message: "the turn was cancelled outside the console", Cause: queue.CauseUnknown}, contract.SessionIdle, "")
	case kagent.StateInputRequired:
		to, state := queue.StateWaitingInput, contract.SessionWaitingInput
		if turn.Ask != nil && turn.Ask.Kind == kagent.AskApproval {
			to, state = queue.StateWaitingApproval, contract.SessionWaitingApproval
		}
		_, terr := w.s.o.Queue.Transition(ctx, actor, run.ID, run.Attempt, to, nil, w.sessionAs(run.SessionID, state, ""))
		if errors.Is(terr, queue.ErrConflict) {
			return true, nil
		}
		return terr == nil, terr
	}
	return false, nil
}

// closeOpenCalls ends every tool call of the session that has no result: the stop of the turn is its result.
func (w *Watcher) closeOpenCalls(ctx context.Context, session string) error {
	rows, err := w.s.o.Pool.Query(ctx, `SELECT c.item_id, c.turn_id, c.tool FROM session_items c
		WHERE c.session_id = $1 AND c.kind = 'tool_call' AND NOT EXISTS (SELECT 1 FROM session_items r
			WHERE r.session_id = c.session_id AND r.kind = 'tool_result' AND r.tool->>'call_id' = c.tool->>'call_id')`, session)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ends []transcript.Item
	for rows.Next() {
		var id, turn string
		var tool *contract.ToolCall
		if err := rows.Scan(&id, &turn, &tool); err != nil {
			return err
		}
		ends = append(ends, transcript.Item{ID: "stopped-" + id, TurnID: turn, Role: transcript.RoleAgent, Kind: transcript.KindToolResult,
			Tool: &transcript.Tool{CallID: tool.CallID, Name: tool.Name, Output: "interrupted", IsError: true}})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return w.storeItems(ctx, session, ends)
}

// recoverIfCrashed recovers a run whose turn failed because its session crashed, the way health does. handled
// is false when the session did not crash, or the run is no longer the one working on it. An error of kagent
// leaves the run as it is: only an answer ends or recovers it.
func (w *Watcher) recoverIfCrashed(ctx context.Context, run queue.Run) (handled, over bool, err error) {
	cur, err := w.s.o.Queue.Get(ctx, run.ID)
	if err != nil {
		return true, false, err
	}
	if cur.Attempt != run.Attempt || cur.State == queue.StateRecovering {
		return true, true, nil // the recovery, or a later attempt, has the run: this turn is not its turn
	}
	if cur.State != queue.StateRunning {
		return false, false, nil
	}
	ks, err := w.s.o.Kagent.GetSession(ctx, run.SessionID)
	switch {
	case errors.Is(err, kagent.ErrSessionGone):
		return false, false, nil
	case err != nil && w.s.o.Reach.Outage(ctx):
		return true, false, nil
	case err != nil:
		return true, false, err
	case ks.State != kagent.RuntimeFailed:
		return false, false, nil
	}
	over, err = w.recoverSession(ctx, cur, ks, true)
	return true, over, err
}

// quiet reports whether nothing more comes from the turn by itself: it is over or asks a person.
func quiet(t kagent.Turn) bool { return t.State.Ended() || t.State == kagent.StateInputRequired }

// pollWaiting looks at a run that waits for a person: when the turn is no longer waiting, the
// answer was given, and the run works again.
func (w *Watcher) pollWaiting(ctx context.Context, run queue.Run, f *follower) error {
	turnID, err := w.turnOf(ctx, run)
	if err != nil {
		return err
	}
	turn, err := w.s.o.Kagent.GetTurn(ctx, run.SessionID, turnID)
	if err != nil {
		// A session that is gone, or that kagent cannot read while it reads others, ends the wait: a
		// person cannot answer a question nobody can receive.
		if _, herr := w.health(ctx, run, f, turnID, err); herr != nil {
			return herr
		}
		return err
	}
	f.failing = nil
	if turn.State == kagent.StateInputRequired {
		return nil
	}
	if turn.State.Ended() {
		_, err := w.settled(ctx, run, f, turn, newTurnState())
		return err
	}
	if _, err := w.s.o.Queue.Transition(ctx, watcherActor, run.ID, run.Attempt, queue.StateRunning, nil, w.sessionAs(run.SessionID, contract.SessionWorking, "")); err != nil && !errors.Is(err, queue.ErrConflict) {
		return err
	}
	return nil
}

// health looks at a session on the poll, or after the error seen about its turn: one that is gone, has
// crashed, or has been silent for longer than the policy allows goes to queue.Recover. Only an answer
// of kagent leads there. It returns true when the watch of the turn is over.
func (w *Watcher) health(ctx context.Context, run queue.Run, f *follower, turnID string, seen error) (over bool, err error) {
	ks, err := w.s.o.Kagent.GetSession(ctx, run.SessionID)
	if err == nil {
		err = seen
	}
	if errors.Is(err, kagent.ErrSessionGone) {
		return w.recover(ctx, run, queue.RecoverInput{Actor: queue.ActorGone})
	}
	if err != nil {
		return w.troubled(ctx, run, f)
	}
	crashed := ks.State == kagent.RuntimeFailed
	if !crashed {
		last, err := w.lastActivity(ctx, run.SessionID)
		if err != nil {
			return false, err
		}
		if silence, err := w.reachableSince(ctx, last); err != nil || silence < w.s.o.Queue.Policy().Recovery.SilentAfter {
			return false, err
		}
	}
	// The stream can have died unnoticed, so what looks silent or crashed may be done, or wait for an
	// answer: the turn itself is read before anything is cancelled or reverted.
	turn, err := w.s.o.Kagent.GetTurn(ctx, run.SessionID, turnID)
	if err != nil && !errors.Is(err, kagent.ErrSessionGone) {
		if !crashed {
			return w.troubled(ctx, run, f)
		}
		if w.s.o.Reach.Outage(ctx) {
			return false, nil
		}
	}
	f.failing = nil
	if err == nil && (turn.State == kagent.StateCompleted || (!crashed && quiet(turn))) {
		return w.settled(ctx, run, f, turn, newTurnState())
	}
	return w.recoverSession(ctx, run, ks, crashed)
}

// recoverSession hands a session that crashed, or went silent, to queue.Recover with what kagent says of its actor.
func (w *Watcher) recoverSession(ctx context.Context, run queue.Run, ks kagent.Session, crashed bool) (over bool, err error) {
	in := queue.RecoverInput{Actor: queue.ActorUnknown}
	ai, err := w.s.o.Kagent.ActorOfSession(ctx, run.SessionID, "")
	switch {
	case err == nil && ai.State == kagent.ActorCrashed:
		in.Actor, in.CrashMessage = queue.ActorCrashed, ai.CrashMessage
	case err == nil:
		in.Actor = queue.ActorAlive
	case errors.Is(err, kagent.ErrSessionGone):
		in.Actor = queue.ActorGone
	case w.s.o.Reach.Outage(ctx):
		return false, nil
	case crashed:
		in.Actor, in.CrashMessage = queue.ActorCrashed, ks.FailureMessage
	}
	return w.recover(ctx, run, in)
}

// troubled judges an error of kagent about a session that says neither that it is gone nor that it
// crashed. When kagent answers about no session, it is an outage and says nothing about this one. When
// it answers about others, the session has the time of a silence, then the run is recovered.
func (w *Watcher) troubled(ctx context.Context, run queue.Run, f *follower) (over bool, err error) {
	if w.s.o.Reach.Outage(ctx) {
		return false, nil
	}
	if f.failing == nil {
		now, err := w.s.o.Clock.Now(ctx, w.s.o.Pool)
		if err != nil {
			return false, err
		}
		f.failing = &now
		return false, nil
	}
	if failing, err := w.reachableSince(ctx, *f.failing); err != nil || failing < w.s.o.Queue.Policy().Recovery.SilentAfter {
		return false, err
	}
	return w.recover(ctx, run, queue.RecoverInput{Actor: queue.ActorUnknown, SessionFailing: true})
}

func (w *Watcher) lastActivity(ctx context.Context, session string) (last time.Time, err error) {
	err = w.s.o.Pool.QueryRow(ctx, "SELECT last_activity_at FROM sessions WHERE id = $1", session).Scan(&last)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return last, err
}

func (w *Watcher) reachableSince(ctx context.Context, from time.Time) (time.Duration, error) {
	now, err := w.s.o.Clock.Now(ctx, w.s.o.Pool)
	if err != nil {
		return 0, err
	}
	return reach.Since(ctx, w.s.o.Pool, from, now)
}

// recover hands what kagent answered to queue.Recover and shows the decision on the session.
func (w *Watcher) recover(ctx context.Context, run queue.Run, in queue.RecoverInput) (over bool, err error) {
	if in.LastActivity, err = w.lastActivity(ctx, run.SessionID); err != nil {
		return false, err
	}
	in.LastTool = w.lastTool(ctx, run.SessionID)
	dec, err := w.s.o.Queue.Recover(ctx, watcherActor, run.ID, in, func(ctx context.Context, tx pgx.Tx, r queue.Run) error {
		if r.State == queue.StateFailed {
			return w.setStateIn(ctx, tx, run.SessionID, contract.SessionCrashed, contract.Cause(r.Outcome.Cause))
		}
		state := contract.SessionStalled
		if c := r.Recovery.Cause; c != queue.CauseSilent && c != queue.CauseUnknown {
			state = contract.SessionCrashed
		}
		return w.setStateIn(ctx, tx, run.SessionID, state, contract.Cause(r.Recovery.Cause))
	})
	if err != nil {
		if errors.Is(err, queue.ErrConflict) {
			return false, nil
		}
		return false, err
	}
	return dec.Action != queue.ActionNone, nil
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

// overAfterAll reports whether the turn of a recovering run needs no recovery. An error of kagent is no
// reason to stop: the try itself will meet it.
func (w *Watcher) overAfterAll(ctx context.Context, run queue.Run) (bool, error) {
	var turnID string
	if err := w.s.o.Pool.QueryRow(ctx, "SELECT turn_id FROM run_attempts WHERE run_id = $1 AND number = $2", run.ID, run.Attempt).Scan(&turnID); err != nil {
		return false, err
	}
	turn, err := w.s.o.Kagent.GetTurn(ctx, run.SessionID, turnID)
	if err != nil {
		return false, nil
	}
	return turn.State == kagent.StateCompleted ||
		(turn.State == kagent.StateInputRequired && run.Recovery.Action == queue.ActionCancelAndContinue), nil
}

// recoverSide does what the recovery decided: revert the crashed session, or cancel its silent
// turn, and puts the run back in the queue to continue. A try that fails is counted by the queue,
// which spaces the tries and in the end fails the run with the cause and the error; one that failed
// because kagent was out of reach is no try. Before every try it looks at the turn: one that has
// completed after all, or asks a person, gives the run back to the watch of the turn.
func (w *Watcher) recoverSide(ctx context.Context, run queue.Run) error {
	if run.Recovery == nil || run.Recovery.Failed != nil || (run.CancelRequestedAt != nil && run.Recovery.Action == queue.ActionCancelAndContinue) {
		return nil // the dispatcher stops the session of a cancelled run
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
	over, err := w.overAfterAll(rctx, run)
	if err != nil {
		return err
	}
	if over {
		if _, err := w.s.o.Queue.Reopen(ctx, watcherActor, run.ID); err != nil && !errors.Is(err, queue.ErrConflict) {
			return err
		}
		return nil
	}
	switch run.Recovery.Action {
	case queue.ActionRevertAndContinue:
		_, err = w.s.o.Kagent.RevertSession(rctx, run.SessionID)
	case queue.ActionCancelAndContinue:
		_, err = w.s.o.Kagent.CancelOpenTurns(rctx, run.SessionID)
	}
	if err != nil && !errors.Is(err, kagent.ErrSessionGone) && w.s.o.Reach.Outage(ctx) {
		return ctx.Err()
	}
	if errors.Is(err, kagent.ErrSessionGone) || (run.Recovery.Action == queue.ActionRevertAndContinue && errors.Is(err, kagent.ErrInvalid)) {
		err = nil // nothing to revert or to cancel: the continue says what is left
	}
	if err != nil {
		_, ferr := w.s.o.Queue.RecoverFailed(ctx, watcherActor, run.ID, err, func(ctx context.Context, tx pgx.Tx, r queue.Run) error {
			if r.Recovery.Failed == nil {
				return nil
			}
			return w.setStateIn(ctx, tx, run.SessionID, contract.SessionFailed, contract.Cause(run.Recovery.Cause))
		})
		if ferr != nil && !errors.Is(ferr, queue.ErrConflict) {
			return ferr
		}
		return nil
	}
	if _, err := w.s.o.Queue.Recovered(ctx, watcherActor, run.ID, w.sessionAs(run.SessionID, contract.SessionWorking, "")); err != nil && !errors.Is(err, queue.ErrConflict) {
		return err
	}
	return nil
}
