package app

import (
	"context"
	"time"

	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/runs"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

// retentionEvery is how often rows past their retention are removed.
const retentionEvery = 10 * time.Minute

// compose plugs the area packages into Services and collects their loops.
func (a *App) compose(_ context.Context, _ Options) error {
	policy, err := a.Config.QueuePolicy()
	if err != nil {
		return err
	}
	a.Clock = &store.Clock{}
	a.Queue, err = queue.New(a.Pool, a.Clock, policy, transcript.Mask)
	if err != nil {
		return err
	}
	a.Runs = runs.New(runs.Options{Queue: a.Queue, Pool: a.Pool, Clock: a.Clock, Mask: transcript.Mask})
	a.Services.Runs, a.Services.Queue = a.Runs, a.Runs

	a.AddLoop(Loop{Name: "retention", Run: func(ctx context.Context) error {
		return every(ctx, retentionEvery, func(ctx context.Context) error {
			_, err := a.Runs.Purge(ctx, a.Config.StoreRetention())
			return err
		})
	}})
	return nil
}

// every runs f now and then after each pause, until ctx ends; the first error ends it.
func every(ctx context.Context, pause time.Duration, f func(context.Context) error) error {
	for {
		if err := f(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
	}
}
