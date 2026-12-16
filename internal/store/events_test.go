package store_test

import (
	"context"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func ev(id string) store.NewEvent {
	return store.NewEvent{Type: "run.updated", Subject: store.Subject{Kind: "run", ID: id}, Data: map[string]any{"id": id}}
}

func TestEvents_RolledBackChangeLeavesNoEvent(t *testing.T) {
	p := storetest.New(t)
	err := store.InTx(t.Context(), p, func(tx pgx.Tx) error {
		if _, err := store.AppendEvent(t.Context(), tx, ev("1")); err != nil {
			return err
		}
		return context.Canceled // the change fails after the event was written
	})
	if err == nil {
		t.Fatal("transaction should fail")
	}
	got, err := store.ListEvents(t.Context(), p, 0, 10)
	if err != nil || len(got) != 0 {
		t.Fatalf("events = %v, err %v; want none", got, err)
	}
}

func TestEvents_ListAfterCursorInOrder(t *testing.T) {
	p := storetest.New(t)
	var ids []int64
	for _, s := range []string{"a", "b", "c"} {
		if err := store.InTx(t.Context(), p, func(tx pgx.Tx) error {
			id, err := store.AppendEvent(t.Context(), tx, ev(s))
			ids = append(ids, id)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.ListEvents(t.Context(), p, ids[0], 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != ids[1] || got[1].ID != ids[2] || got[0].Subject.ID != "b" {
		t.Fatalf("events after %d = %+v", ids[0], got)
	}
	if got, _ = store.ListEvents(t.Context(), p, 0, 2); len(got) != 2 {
		t.Fatalf("limit 2 returned %d", len(got))
	}
}

// The writer that took the first id must commit before the next writer gets an id, so a reader
// that saw an id has seen every lower one.
func TestEvents_SlowWriterCannotBeOvertaken(t *testing.T) {
	p := storetest.New(t)
	ctx := t.Context()
	slow, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = slow.Rollback(context.WithoutCancel(ctx)) }()
	slowID, err := store.AppendEvent(ctx, slow, ev("slow"))
	if err != nil {
		t.Fatal(err)
	}
	fastDone := make(chan int64, 1)
	go func() {
		var id int64
		err := store.InTx(ctx, p, func(tx pgx.Tx) error {
			var err error
			id, err = store.AppendEvent(ctx, tx, ev("fast"))
			return err
		})
		if err != nil {
			t.Error(err)
		}
		fastDone <- id
	}()
	select {
	case <-fastDone:
		t.Fatal("a later writer committed an event while an earlier one was still open")
	case <-time.After(300 * time.Millisecond):
	}
	if got, _ := store.ListEvents(ctx, p, 0, 10); len(got) != 0 {
		t.Fatalf("reader saw %v before the slow writer committed", got)
	}
	if err := slow.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	fastID := <-fastDone
	got, _ := store.ListEvents(ctx, p, 0, 10)
	if len(got) != 2 || got[0].ID != slowID || got[1].ID != fastID || slowID >= fastID {
		t.Fatalf("events = %+v (slow %d, fast %d)", got, slowID, fastID)
	}
}

// Many writers with random delays and rollbacks, one reader that polls with its cursor: the reader
// sees exactly the committed rows, each once, in id order.
func TestEvents_ReaderNeverSkipsRowsOfSlowerTransactions(t *testing.T) {
	p := storetest.New(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var seen []int64
	readerDone := make(chan struct{})
	stop := make(chan struct{})
	go func() {
		defer close(readerDone)
		var cursor int64
		for {
			finished := false
			select {
			case <-stop:
				finished = true
			default:
			}
			rows, err := store.ListEvents(ctx, p, cursor, 7)
			if err != nil {
				t.Error(err)
				return
			}
			for _, r := range rows {
				seen = append(seen, r.ID)
				cursor = r.ID
			}
			if finished && len(rows) == 0 {
				return
			}
			if len(rows) == 0 {
				time.Sleep(time.Millisecond)
			}
		}
	}()
	var wg sync.WaitGroup
	for w := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 8 {
				_ = store.InTx(ctx, p, func(tx pgx.Tx) error {
					time.Sleep(time.Duration(rand.IntN(8)) * time.Millisecond)
					if _, err := store.AppendEvent(ctx, tx, ev("x")); err != nil {
						return err
					}
					time.Sleep(time.Duration(rand.IntN(8)) * time.Millisecond)
					if (w+i)%5 == 0 {
						return context.Canceled // rolls back, leaving a hole in the ids
					}
					return nil
				})
			}
		}()
	}
	wg.Wait()
	close(stop)
	<-readerDone
	var want []int64
	rows, err := p.Query(ctx, "SELECT id FROM events ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		want = append(want, id)
	}
	if len(want) == 0 || len(seen) != len(want) {
		t.Fatalf("reader saw %d events, table has %d", len(seen), len(want))
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("seen[%d] = %d, want %d", i, seen[i], want[i])
		}
	}
}

func TestEvents_NotifyIsSentOnCommit(t *testing.T) {
	p := storetest.New(t)
	ctx := t.Context()
	conn, err := p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "LISTEN "+store.EventsChannel); err != nil {
		t.Fatal(err)
	}
	if err := store.InTx(ctx, p, func(tx pgx.Tx) error {
		_, err := store.AppendEvent(ctx, tx, ev("1"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := conn.Conn().WaitForNotification(wctx); err != nil {
		t.Fatalf("no notification after commit: %v", err)
	}
}
