// Package ttl holds one cached value that is reloaded at most once at a time.
package ttl

import (
	"context"
	"sync"
	"time"
)

// loadTimeout bounds a load; it runs detached from the callers, so one caller leaving does not
// fail the others.
const loadTimeout = 15 * time.Second

type flight[T any] struct {
	done chan struct{}
	val  T
	err  error
}

// Cache keeps the last value for TTL. Callers that find it stale share one load; none of them holds
// a lock while the load runs, and each leaves when its own ctx ends.
type Cache[T any] struct {
	TTL time.Duration
	// Now is the clock; time.Now when nil.
	Now func() time.Time

	mu     sync.Mutex
	val    T
	at     time.Time
	have   bool
	flight *flight[T]
}

func (c *Cache[T]) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Get returns the cached value or the result of load. A failed load is not cached.
func (c *Cache[T]) Get(ctx context.Context, load func(context.Context) (T, error)) (T, error) {
	c.mu.Lock()
	if c.have && c.now().Sub(c.at) < c.TTL {
		v := c.val
		c.mu.Unlock()
		return v, nil
	}
	f := c.flight
	if f == nil {
		f = &flight[T]{done: make(chan struct{})}
		c.flight = f
		go func() {
			lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), loadTimeout)
			defer cancel()
			f.val, f.err = load(lctx)
			c.mu.Lock()
			if f.err == nil {
				c.val, c.at, c.have = f.val, c.now(), true
			}
			c.flight = nil
			c.mu.Unlock()
			close(f.done)
		}()
	}
	c.mu.Unlock()
	select {
	case <-f.done:
		return f.val, f.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}
