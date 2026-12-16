// Package events serves the event log: the global stream, event_list, and the Hub that wakes
// readers when Postgres says that something was written.
package events

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Hub tells readers that the database may have news. It listens on channels of Postgres on a
// connection of its own and also wakes everyone every poll interval, because a NOTIFY is only a hint:
// it is lost while the connection is down. A reader gets Changed before it reads, reads, and if
// there was nothing waits on the channel it got: no wake-up can fall between the read and the wait.
type Hub struct {
	pool     *pgxpool.Pool
	channels []string
	poll     time.Duration

	mu   sync.Mutex
	next chan struct{}
}

// NewHub returns a Hub over the channels; Run starts it. poll defaults to 2 s.
func NewHub(pool *pgxpool.Pool, poll time.Duration, channels ...string) *Hub {
	if poll <= 0 {
		poll = 2 * time.Second
	}
	return &Hub{pool: pool, channels: channels, poll: poll, next: make(chan struct{})}
}

// Changed returns a channel that is closed at the next wake-up.
func (h *Hub) Changed() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.next
}

func (h *Hub) wake() {
	h.mu.Lock()
	defer h.mu.Unlock()
	close(h.next)
	h.next = make(chan struct{})
}

// Notify wakes every reader now, as a NOTIFY would.
func (h *Hub) Notify() { h.wake() }

// Wait blocks until the next wake-up, d, or ctx. It returns false when d or ctx ended it.
func (h *Hub) Wait(ctx context.Context, changed <-chan struct{}, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-changed:
		return true
	case <-t.C:
	case <-ctx.Done():
	}
	return false
}

// Run listens until ctx ends. It reconnects after an error.
func (h *Hub) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if err := h.listen(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("events: listening failed, polling until it works again", "err", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(h.poll):
			h.wake()
		}
	}
}

func (h *Hub) listen(ctx context.Context) error {
	c, err := h.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer c.Release()
	for _, ch := range h.channels {
		if _, err := c.Exec(ctx, "LISTEN "+ch); err != nil {
			return err
		}
	}
	defer func() { _, _ = c.Exec(context.WithoutCancel(ctx), "UNLISTEN *") }()
	for {
		wctx, cancel := context.WithTimeout(ctx, h.poll)
		_, err := c.Conn().WaitForNotification(wctx)
		cancel()
		if ctx.Err() != nil {
			return nil
		}
		if err != nil && wctx.Err() == nil { // not our own timeout: the connection is bad
			return err
		}
		h.wake()
	}
}
