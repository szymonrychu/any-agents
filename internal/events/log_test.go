package events_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/events"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

type fakeSessions struct {
	mu    sync.Mutex
	state string
	items []contract.Item
	gone  bool
	err   error
}

func (f *fakeSessions) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeSessions) SessionGet(_ context.Context, in contract.SessionIDIn) (contract.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return contract.Session{}, f.err
	}
	if f.gone {
		return contract.Session{}, ops.NotFound("no")
	}
	return contract.Session{ID: in.ID, Name: f.state}, nil
}

func (f *fakeSessions) SessionItems(_ context.Context, in contract.SessionItemsIn) (ops.List[contract.Item], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	after, _ := strconv.ParseInt(in.After, 10, 64)
	out := ops.List[contract.Item]{NextCursor: in.After}
	for _, it := range f.items {
		if it.Seq > after {
			out.Items = append(out.Items, it)
			out.NextCursor = strconv.FormatInt(it.Seq, 10)
		}
	}
	return out, nil
}

func (f *fakeSessions) add(seq int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = append(f.items, contract.Item{Seq: seq, ID: "i" + strconv.FormatInt(seq, 10)})
}

type rig struct {
	pool *pgxpool.Pool
	hub  *events.Hub
	log  *events.Log
	sess *fakeSessions
}

func newRig(t *testing.T, rewrite func(context.Context, store.Event) (json.RawMessage, error)) *rig {
	t.Helper()
	pool := storetest.New(t)
	hub := events.NewHub(pool, 50*time.Millisecond, store.EventsChannel)
	go hub.Run(t.Context())
	if rewrite == nil {
		rewrite = func(_ context.Context, e store.Event) (json.RawMessage, error) { return e.Data, nil }
	}
	sess := &fakeSessions{}
	return &rig{pool, hub, events.NewLog(events.Options{Pool: pool, Hub: hub, Rewrite: rewrite, Sessions: sess}), sess}
}

func (r *rig) add(t *testing.T, typ string) int64 {
	t.Helper()
	var id int64
	err := store.InTx(t.Context(), r.pool, func(tx pgx.Tx) (err error) {
		id, err = store.AppendEvent(t.Context(), tx, store.NewEvent{Type: typ, Subject: store.Subject{Kind: "run", ID: "1"}, Data: map[string]any{"n": typ}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func next(t *testing.T, ch <-chan httpapi.Event) httpapi.Event {
	t.Helper()
	select {
	case e, ok := <-ch:
		if !ok {
			t.Fatal("the stream closed")
		}
		return e
	case <-time.After(10 * time.Second):
		t.Fatal("no event")
	}
	return httpapi.Event{}
}

func TestEventsResumeByIDSendsOnlyWhatFollowsThenLiveEvents(t *testing.T) {
	r := newRig(t, nil)
	first, second := r.add(t, "run.created"), r.add(t, "run.updated")
	ch, err := r.log.Events(t.Context(), strconv.FormatInt(first, 10), "")
	if err != nil {
		t.Fatal(err)
	}
	if e := next(t, ch); e.ID != strconv.FormatInt(second, 10) || e.Name != "run.updated" {
		t.Fatalf("first event after the cursor = %+v", e)
	}
	third := r.add(t, "run.updated")
	if e := next(t, ch); e.ID != strconv.FormatInt(third, 10) {
		t.Fatalf("live event = %+v", e)
	}
}

func TestEventsWithoutACursorStartAtNow(t *testing.T) {
	r := newRig(t, nil)
	r.add(t, "run.created")
	ch, err := r.log.Events(t.Context(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	live := r.add(t, "run.updated")
	if e := next(t, ch); e.ID != strconv.FormatInt(live, 10) {
		t.Fatalf("event = %+v", e)
	}
}

func TestACursorBelowTheFloorIsTooOldButOneAtTheFloorIsNot(t *testing.T) {
	r := newRig(t, nil)
	a, b := r.add(t, "run.created"), r.add(t, "run.updated")
	if _, err := r.pool.Exec(t.Context(), "UPDATE event_floor SET through = $1", a); err != nil {
		t.Fatal(err)
	}
	if _, err := r.log.Events(t.Context(), strconv.FormatInt(a-1, 10), ""); !errors.Is(err, httpapi.ErrCursorTooOld) {
		t.Fatalf("below the floor: %v", err)
	}
	ch, err := r.log.Events(t.Context(), strconv.FormatInt(a, 10), "")
	if err != nil {
		t.Fatalf("at the floor: %v", err)
	}
	if e := next(t, ch); e.ID != strconv.FormatInt(b, 10) {
		t.Fatalf("event = %+v", e)
	}
	if _, err := r.log.List(t.Context(), contract.EventListIn{After: strconv.FormatInt(a-1, 10)}); err == nil {
		t.Fatal("event_list accepted a cursor that is too old")
	}
}

func TestAnEventThatCannotBeRewrittenIsSkippedAndTheStreamGoesOn(t *testing.T) {
	bad := int64(0)
	r := newRig(t, func(_ context.Context, e store.Event) (json.RawMessage, error) {
		if e.ID == bad {
			return nil, errors.New("broken payload")
		}
		return e.Data, nil
	})
	before := events.RewriteErrors()
	bad = r.add(t, "run.created")
	good := r.add(t, "run.updated")
	ch, err := r.log.Events(t.Context(), "0", "")
	if err != nil {
		t.Fatal(err)
	}
	if e := next(t, ch); e.ID != strconv.FormatInt(good, 10) {
		t.Fatalf("event = %+v, want the one after the bad one", e)
	}
	page, err := r.log.List(t.Context(), contract.EventListIn{})
	if err != nil || len(page.Items) != 1 || page.NextCursor != strconv.FormatInt(good, 10) {
		t.Fatalf("list = %+v, %v", page, err)
	}
	if events.RewriteErrors() <= before {
		t.Fatal("the skipped event was not counted")
	}
}

func TestSessionStreamSendsEachItemOnceAcrossTheOverlapOfWakeAndPoll(t *testing.T) {
	r := newRig(t, nil)
	r.sess.add(1)
	ch, err := r.log.SessionStream(t.Context(), "s1", "0")
	if err != nil {
		t.Fatal(err)
	}
	if e := next(t, ch); e.Name != "state" {
		t.Fatalf("first = %+v", e)
	}
	if e := next(t, ch); e.Name != "item" || e.ID != "1" {
		t.Fatalf("second = %+v", e)
	}
	for seq := int64(2); seq <= 4; seq++ {
		r.sess.add(seq)
		r.hub.Notify() // a wake-up for every item, as a notify and the poll together give
	}
	for want := int64(2); want <= 4; want++ {
		e := next(t, ch)
		for e.Name == "state" {
			e = next(t, ch)
		}
		if e.ID != strconv.FormatInt(want, 10) {
			t.Fatalf("item %d arrived as %+v (a duplicate or a gap)", want, e)
		}
	}
}

func TestSessionStreamResumesAfterTheGivenSeqAndEndsWhenTheSessionIsDeleted(t *testing.T) {
	r := newRig(t, nil)
	r.sess.add(1)
	r.sess.add(2)
	ch, err := r.log.SessionStream(t.Context(), "s1", "1")
	if err != nil {
		t.Fatal(err)
	}
	var item httpapi.Event
	for item.Name != "item" {
		item = next(t, ch)
	}
	if item.ID != "2" {
		t.Fatalf("resumed with %+v, want seq 2", item)
	}
	r.sess.mu.Lock()
	r.sess.gone = true
	r.sess.mu.Unlock()
	r.hub.Notify()
	for {
		if e := next(t, ch); e.Name == "end" {
			return
		}
	}
}

func TestEventListWaitReturnsAtTheDeadlineWithTheSameCursor(t *testing.T) {
	r := newRig(t, nil)
	start := time.Now()
	page, err := r.log.List(t.Context(), contract.EventListIn{After: "0", Wait: "300ms"})
	if err != nil || len(page.Items) != 0 || page.NextCursor != "0" || time.Since(start) < 250*time.Millisecond {
		t.Fatalf("page %+v err %v after %s", page, err, time.Since(start))
	}
}

// flaky fails the next n calls of a rewrite with err, then works.
type flaky struct {
	mu  sync.Mutex
	n   int
	err error
}

func (f *flaky) take() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.n > 0 {
		f.n--
		return f.err
	}
	return nil
}

func TestATransientErrorNeverSkipsAnEventTheStreamTriesAgain(t *testing.T) {
	for name, cause := range map[string]error{
		"marked by the rewrite": events.Transient(errors.New("kagent does not answer")),
		"database":              &pgconn.PgError{Code: "57P01", Message: "terminating connection"},
		"deadline of a call":    context.DeadlineExceeded,
		"cancelled call":        context.Canceled,
	} {
		t.Run(name, func(t *testing.T) {
			f := &flaky{n: 2, err: cause}
			r := newRig(t, func(_ context.Context, e store.Event) (json.RawMessage, error) { return e.Data, f.take() })
			before := events.RewriteErrors()
			first, second := r.add(t, "queue.updated"), r.add(t, "run.updated")
			ch, err := r.log.Events(t.Context(), "0", "")
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []int64{first, second} {
				if e := next(t, ch); e.ID != strconv.FormatInt(want, 10) {
					t.Fatalf("event = %+v, want %d", e, want)
				}
			}
			if events.RewriteErrors() != before {
				t.Fatal("a transient error was counted as a skipped event")
			}
		})
	}
}

func TestEventListDoesNotMoveItsCursorPastAnEventThatFailedForATransientReason(t *testing.T) {
	var fail atomic.Int64
	r := newRig(t, func(_ context.Context, e store.Event) (json.RawMessage, error) {
		if e.ID == fail.Load() {
			return nil, events.Transient(errors.New("kagent does not answer"))
		}
		return e.Data, nil
	})
	first, second := r.add(t, "run.created"), r.add(t, "queue.updated")
	fail.Store(second)
	page, err := r.log.List(t.Context(), contract.EventListIn{})
	if err != nil || len(page.Items) != 1 || page.NextCursor != strconv.FormatInt(first, 10) {
		t.Fatalf("page = %+v, %v: what was read must come with the cursor before the failed event", page, err)
	}
	if page, err := r.log.List(t.Context(), contract.EventListIn{After: page.NextCursor}); err == nil {
		t.Fatalf("a page that starts with the failed event = %+v, want an error", page)
	}
	fail.Store(0)
	if page, err := r.log.List(t.Context(), contract.EventListIn{After: page.NextCursor}); err != nil || len(page.Items) != 1 {
		t.Fatalf("page = %+v, %v", page, err)
	}
}

func TestAnEventWhoseActorCannotBeReadIsSkippedAloneAndTheStreamGoesOn(t *testing.T) {
	r := newRig(t, nil)
	bad, good := r.add(t, "run.created"), r.add(t, "run.updated")
	if _, err := r.pool.Exec(t.Context(), `UPDATE events SET actor = '"text"' WHERE id = $1`, bad); err != nil {
		t.Fatal(err)
	}
	ch, err := r.log.Events(t.Context(), "0", "")
	if err != nil {
		t.Fatal(err)
	}
	if e := next(t, ch); e.ID != strconv.FormatInt(good, 10) {
		t.Fatalf("event = %+v", e)
	}
}

func TestTheStreamsOutliveADatabaseThatFailsForAWhile(t *testing.T) {
	r := newRig(t, nil)
	ch, err := r.log.Events(t.Context(), "0", "")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := r.log.SessionStream(t.Context(), "s1", "0")
	if err != nil {
		t.Fatal(err)
	}
	if e := next(t, sess); e.Name != "state" {
		t.Fatalf("first = %+v", e)
	}
	if _, err := r.pool.Exec(t.Context(), "ALTER TABLE events RENAME TO events_away"); err != nil {
		t.Fatal(err)
	}
	r.sess.fail(errors.New("database is away"))
	r.hub.Notify()
	time.Sleep(300 * time.Millisecond)
	if _, err := r.pool.Exec(t.Context(), "ALTER TABLE events_away RENAME TO events"); err != nil {
		t.Fatal(err)
	}
	r.sess.add(1)
	r.sess.fail(nil)
	id := r.add(t, "run.created")
	if e := next(t, ch); e.ID != strconv.FormatInt(id, 10) {
		t.Fatalf("event = %+v", e)
	}
	if e := next(t, sess); e.Name != "item" || e.ID != "1" {
		t.Fatalf("item = %+v", e)
	}
}

func TestEventListByProjectKeepsOwnAndClusterWideEventsAndPagesPastTheRest(t *testing.T) {
	r := newRig(t, nil)
	add := func(typ, kind, id string, data map[string]any) {
		t.Helper()
		err := store.InTx(t.Context(), r.pool, func(tx pgx.Tx) error {
			_, err := store.AppendEvent(t.Context(), tx, store.NewEvent{Type: typ, Subject: store.Subject{Kind: kind, ID: id}, Data: data})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	add("session.updated", "session", "s1", map[string]any{"project_id": "a", "agent": map[string]any{"namespace": "n", "name": "x"}})
	add("session.updated", "session", "s2", map[string]any{"project_id": "b"})
	add("approval.created", "approval", "9", map[string]any{"session_id": "gone"})
	add("health.updated", "health", "kagent", map[string]any{"component": "kagent"})
	add("attention.created", "attention", "k", map[string]any{"kind": "kagent_unavailable"})
	out, err := r.log.List(t.Context(), contract.EventListIn{ProjectID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range out.Items {
		got = append(got, e.Type+":"+e.Subject.ID)
	}
	want := []string{"session.updated:s1", "health.updated:kagent", "attention.created:k"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("events = %v, want %v", got, want)
	}
}
