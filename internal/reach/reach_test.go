package reach_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/reach"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

type rig struct {
	t      *testing.T
	pool   *pgxpool.Pool
	clock  *store.Clock
	down   atomic.Bool
	probes atomic.Int64
	marks  []bool // what Mark was told: down or not
	rec    *reach.Record
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, pool: storetest.New(t), clock: &store.Clock{}}
	r.rec = r.record()
	return r
}

// record is the record as one process of the service has it.
func (r *rig) record() *reach.Record {
	return reach.New(reach.Options{Pool: r.pool, Clock: r.clock, Every: time.Hour,
		Probe: func(context.Context) error {
			r.probes.Add(1)
			if r.down.Load() {
				return errors.New("connection refused")
			}
			return nil
		},
		Mark: func(_ context.Context, _ pgx.Tx, since *time.Time, _ time.Time) error {
			r.marks = append(r.marks, since != nil)
			return nil
		}})
}

func (r *rig) now() time.Time {
	r.t.Helper()
	now, err := r.clock.Now(r.t.Context(), r.pool)
	if err != nil {
		r.t.Fatal(err)
	}
	return now
}

func (r *rig) outage(want bool) {
	r.t.Helper()
	if got := r.rec.Outage(r.t.Context()); got != want {
		r.t.Fatalf("outage = %v, want %v", got, want)
	}
}

// reachable fails the test unless the reachable time since from is about want.
func (r *rig) reachable(from time.Time, want time.Duration) {
	r.t.Helper()
	got, err := reach.Since(r.t.Context(), r.pool, from, r.now())
	if err != nil {
		r.t.Fatal(err)
	}
	if d := got - want; d < -20*time.Second || d > 20*time.Second {
		r.t.Fatalf("reachable time = %s, want about %s", got, want)
	}
}

func TestWithoutAnyObservationAllTimeCounts(t *testing.T) {
	r := newRig(t)
	from := r.now()
	r.clock.Advance(time.Hour)
	r.reachable(from, time.Hour)
	if since, err := reach.DownSince(t.Context(), r.pool); since != nil || err != nil {
		t.Fatalf("down since %v, %v", since, err)
	}
}

func TestOnlyTheTimeInWhichKagentAnsweredCounts(t *testing.T) {
	r := newRig(t)
	r.outage(false)
	from := r.now()
	r.clock.Advance(10 * time.Minute)
	r.outage(false)
	r.reachable(from, 10*time.Minute)

	r.down.Store(true)
	r.outage(true)
	down, err := reach.DownSince(t.Context(), r.pool)
	if err != nil || down == nil {
		t.Fatalf("down since %v, %v", down, err)
	}
	r.clock.Advance(72 * time.Hour)
	r.outage(true)
	r.reachable(from, 10*time.Minute) // the outage that lasts does not count while it lasts
	if again, _ := reach.DownSince(t.Context(), r.pool); !again.Equal(*down) {
		t.Fatalf("the start of the outage moved from %s to %s", down, again)
	}
	r.down.Store(false)
	r.outage(false)
	r.reachable(from, 10*time.Minute) // nor once it is over
	r.clock.Advance(5 * time.Minute)
	r.outage(false)
	r.reachable(from, 15*time.Minute)
	r.reachable(r.now().Add(-2*time.Minute), 2*time.Minute) // a moment after the outage is not touched by it
	if want := []bool{false, false, true, true, false, false}; len(r.marks) != len(want) {
		t.Fatalf("marks = %v", r.marks)
	}
	if n := r.gaps(); n != 1 {
		t.Fatalf("%d gaps stored, want 1", n)
	}
}

func (r *rig) gaps() (n int) {
	r.t.Helper()
	if err := r.pool.QueryRow(r.t.Context(), "SELECT count(*) FROM kagent_gaps WHERE from_at > '-infinity'").Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

// unseen makes the last observation d older by the clock of the database, as if no leader had run.
func (r *rig) unseen(d time.Duration) {
	r.t.Helper()
	if _, err := r.pool.Exec(r.t.Context(), "UPDATE kagent_reach SET ok_db_at = ok_db_at - make_interval(secs => $1)", d.Seconds()); err != nil {
		r.t.Fatal(err)
	}
	r.clock.Advance(d)
}

func TestTimeThatNobodyObservedDoesNotCount(t *testing.T) {
	r := newRig(t)
	r.outage(false)
	from := r.now()
	r.unseen(6 * time.Hour)
	r.reachable(from, 0) // the new leader asks before it has looked itself
	r.rec = r.record()
	r.outage(false)
	r.reachable(from, 0)
	if n := r.gaps(); n != 1 {
		t.Fatalf("%d gaps, want 1", n)
	}
	// A short change of leader costs nothing.
	r.unseen(5 * time.Second)
	r.rec = r.record()
	r.outage(false)
	if n := r.gaps(); n != 1 {
		t.Fatalf("%d gaps after a short change, want 1", n)
	}
}

func TestARestartInTheMiddleOfAnOutageGoesOnWithTheSameOutage(t *testing.T) {
	r := newRig(t)
	r.outage(false)
	from := r.now()
	r.down.Store(true)
	r.outage(true)
	before, _ := reach.DownSince(t.Context(), r.pool)
	r.unseen(time.Hour)
	r.rec = r.record()
	r.outage(true)
	if after, _ := reach.DownSince(t.Context(), r.pool); after == nil || !after.Equal(*before) {
		t.Fatalf("the outage began %v before the restart and %v after it", before, after)
	}
	r.clock.Advance(time.Hour)
	r.down.Store(false)
	r.outage(false)
	r.reachable(from, 0)
}

func TestCallersThatFailTogetherShareOneQuestion(t *testing.T) {
	r := newRig(t)
	asked, let := make(chan struct{}, 8), make(chan struct{})
	rec := reach.New(reach.Options{Pool: r.pool, Clock: r.clock, Every: time.Hour, Probe: func(context.Context) error {
		r.probes.Add(1)
		asked <- struct{}{}
		<-let
		return nil
	}})
	got := make(chan bool, 9)
	go func() { got <- rec.Outage(t.Context()) }()
	<-asked
	for range 8 {
		go func() { got <- rec.Outage(t.Context()) }()
	}
	time.Sleep(200 * time.Millisecond)
	close(let)
	for range 9 {
		if <-got {
			t.Fatal("an outage although kagent answers")
		}
	}
	if n := r.probes.Load(); n != 2 { // the one under way says nothing about a failure that came after it began
		t.Fatalf("kagent was asked %d times, want 2", n)
	}
}

func TestAReplicaThatLostTheLeadRecordsNothingAndDecidesNothing(t *testing.T) {
	r := newRig(t)
	r.outage(false)
	epoch, err := store.TakeEpoch(t.Context(), r.pool, "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.TakeEpoch(t.Context(), r.pool, "b"); err != nil {
		t.Fatal(err)
	}
	r.down.Store(true)
	if !r.rec.Outage(store.WithEpoch(t.Context(), epoch)) {
		t.Fatal("an outage was denied")
	}
	if since, _ := reach.DownSince(t.Context(), r.pool); since != nil {
		t.Fatal("a fenced replica wrote to the record")
	}
	r.down.Store(false)
	if !r.rec.Outage(store.WithEpoch(t.Context(), epoch)) {
		t.Fatal("an answer that cannot be recorded must not lead to a decision")
	}
}
