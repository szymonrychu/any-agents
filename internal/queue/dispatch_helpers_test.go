package queue_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/queue"
)

// fakeCapacity answers per agent; an agent that is not set is ready with 100 free slots in pool "default".
type fakeCapacity struct {
	mu     sync.Mutex
	agents map[string]queue.AgentCapacity
	err    error
}

func (f *fakeCapacity) set(agent string, c queue.AgentCapacity) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.agents == nil {
		f.agents = map[string]queue.AgentCapacity{}
	}
	f.agents[agent] = c
}

func (f *fakeCapacity) Agent(_ context.Context, agent string) (queue.AgentCapacity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return queue.AgentCapacity{}, f.err
	}
	if c, ok := f.agents[agent]; ok {
		return c, nil
	}
	return queue.AgentCapacity{Ready: true, Pool: "default", FreeSlots: 100, CanEverFit: true}, nil
}

// fakeStarter is kagent as far as the dispatcher sees it: it deduplicates by message id, so a
// resend gives the same session, and it counts what it really made.
type fakeStarter struct {
	mu        sync.Mutex
	calls     map[string]int    // by message id
	sessions  map[string]string // message id -> session
	runs      map[string]queue.Run
	script    []error // one error per call before it works; a nil entry works
	hook      func()  // called at the start of Start, without the lock
	stops     []string
	stopErr   error
	stopFn    func(ctx context.Context) error // runs before the stop, without the lock
	stopCalls int
}

func newStarter() *fakeStarter {
	return &fakeStarter{calls: map[string]int{}, sessions: map[string]string{}, runs: map[string]queue.Run{}}
}

func (f *fakeStarter) Start(_ context.Context, run queue.Run, messageID string) (queue.Started, error) {
	if f.hook != nil {
		f.hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[messageID]++
	f.runs[messageID] = run
	if len(f.script) > 0 {
		err := f.script[0]
		f.script = f.script[1:]
		if err != nil {
			return queue.Started{}, err
		}
	}
	sess, ok := f.sessions[messageID]
	if !ok {
		sess = run.ContinueSessionID
		if sess == "" {
			sess = fmt.Sprintf("session-%d", len(f.sessions)+1)
		}
		f.sessions[messageID] = sess
	}
	return queue.Started{SessionID: sess, TurnID: "turn-" + messageID}, nil
}

// Stop records the session that was stopped.
func (f *fakeStarter) Stop(ctx context.Context, _ queue.Run, sessionID string) error {
	if f.stopFn != nil {
		if err := f.stopFn(ctx); err != nil {
			return err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopCalls++
	if f.stopErr != nil {
		return f.stopErr
	}
	f.stops = append(f.stops, sessionID)
	return nil
}

func (f *fakeStarter) stopTries() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopCalls
}

func (f *fakeStarter) stopped() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.stops...)
}

// accepted is the number of messages kagent took.
func (f *fakeStarter) accepted() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sessions)
}

func (f *fakeStarter) totalCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		n += c
	}
	return n
}

func (f *fakeStarter) callsFor(messageID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[messageID]
}

var errBoom = errors.New("boom")

// restart makes a new service on the same database, as a restarted process would.
func (e *env) restart(p queue.Policy) *queue.Service {
	svc, err := queue.New(e.pool, e.clock, p, queue.NoMask)
	if err != nil {
		panic(err)
	}
	e.svc = svc
	return e.svc
}

// dispatcher builds a dispatcher with its own owner name.
func (e *env) dispatcher(c queue.Capacity, s queue.Starter, opts ...queue.DispatcherOption) *queue.Dispatcher {
	return queue.NewDispatcher(e.svc, c, s, opts...)
}

// step runs one step and fails the test on an error.
func (e *env) step(t *testing.T, d *queue.Dispatcher) queue.StepResult {
	t.Helper()
	res, err := d.Step(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// stepBracketed runs one step and returns the database time just before and just after it. The
// step reads the same database clock, so a wait it sets starts between the two; comparing the wait
// with a later reading would count the time the test itself spends, which under load is seconds.
func (e *env) stepBracketed(t *testing.T, d *queue.Dispatcher) (before, after time.Time) {
	t.Helper()
	before = e.dbNow(t)
	e.step(t, d)
	return before, e.dbNow(t)
}

// pausedFor fails the test unless until is exactly pause after a moment between before and after.
func pausedFor(t *testing.T, label string, until time.Time, pause time.Duration, before, after time.Time) {
	t.Helper()
	if start := until.Add(-pause); start.Before(before) || start.After(after) {
		t.Fatalf("%s: the wait ends at %s, so it started at %s, outside [%s, %s] for a pause of %s",
			label, until, start, before, after, pause)
	}
}

// noHold queues a grouped run at once, without the grouping window.
var noHold = &queue.HoldPolicy{}

// activeRun makes a run of agent in group that counts as started.
func (e *env) activeRun(t *testing.T, agent, group string) int64 {
	t.Helper()
	r := e.enqueue(t, queue.EnqueueInput{Agent: agent, Hold: noHold}).Run
	e.force(t, r.ID, queue.StateRunning, "active-"+group)
	if _, err := e.pool.Exec(t.Context(), `UPDATE runs SET group_key = $2, pool = 'default' WHERE id = $1`, r.ID, group); err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func (e *env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// dbNow is the time the service sees, including what the test advanced.
func (e *env) dbNow(t *testing.T) time.Time {
	t.Helper()
	now, err := e.clock.Now(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	return now
}
