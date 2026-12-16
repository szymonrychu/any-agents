package ttl_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/ttl"
)

func TestManyCallersShareOneLoadAndALeavingCallerDoesNotFailTheOthers(t *testing.T) {
	var loads atomic.Int32
	release := make(chan struct{})
	c := &ttl.Cache[int]{TTL: time.Minute}
	load := func(context.Context) (int, error) { loads.Add(1); <-release; return 7, nil }
	var wg sync.WaitGroup
	results := make(chan int, 5)
	for range 5 {
		wg.Go(func() {
			v, err := c.Get(t.Context(), load)
			if err != nil {
				t.Error(err)
			}
			results <- v
		})
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Get(gone, load); err == nil {
		t.Fatal("a caller whose ctx ended waited on")
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if loads.Load() != 1 || len(results) != 5 {
		t.Fatalf("%d loads, %d results", loads.Load(), len(results))
	}
	if v, _ := c.Get(t.Context(), load); v != 7 || loads.Load() != 1 {
		t.Fatal("the value was not cached")
	}
}

func TestAnErrorIsNotCachedAndTheValueExpires(t *testing.T) {
	now := time.Unix(0, 0)
	c := &ttl.Cache[int]{TTL: time.Second, Now: func() time.Time { return now }}
	n := 0
	load := func(context.Context) (int, error) {
		n++
		if n == 1 {
			return 0, context.DeadlineExceeded
		}
		return n, nil
	}
	if _, err := c.Get(t.Context(), load); err == nil {
		t.Fatal("no error")
	}
	if v, _ := c.Get(t.Context(), load); v != 2 {
		t.Fatalf("v = %d", v)
	}
	now = now.Add(2 * time.Second)
	if v, _ := c.Get(t.Context(), load); v != 3 {
		t.Fatalf("v = %d after the ttl", v)
	}
}
