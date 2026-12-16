package app

import (
	"context"
	"maps"
	"reflect"
	"time"

	"github.com/szymonrychu/any-agents/internal/queue"
)

const policyEvery = 5 * time.Second

func (a *App) followPolicy(ctx context.Context) {
	base, err := a.Config.QueuePolicy()
	if err != nil || a.Controllers.WaitSynced(ctx) != nil {
		return
	}
	var last queue.Policy
	_ = every(ctx, policyEvery, func(context.Context) error {
		next := overlay(base, a.Controllers.Policy())
		if reflect.DeepEqual(next, last) {
			return nil
		}
		last = next
		if err := a.Queue.SetPolicy(next); err != nil {
			a.Log.Error("the RunPolicies give limits that cannot work; the ones before stay", "err", err)
		}
		return nil
	})
}

func overlay(base, over queue.Policy) queue.Policy {
	p := base
	set(&p.Hold.Quiet, over.Hold.Quiet)
	set(&p.Hold.Max, over.Hold.Max)
	set(&p.Recovery.SilentAfter, over.Recovery.SilentAfter)
	set(&p.Recovery.MaxAttempts, over.Recovery.MaxAttempts)
	set(&p.Recovery.Backoff, over.Recovery.Backoff)
	set(&p.NotAcceptedBackoff, over.NotAcceptedBackoff)
	set(&p.NotAcceptedMax, over.NotAcceptedMax)
	p.AgentLimits = merged(base.AgentLimits, over.AgentLimits)
	p.Quotas = merged(base.Quotas, over.Quotas)
	return p
}

func set[T int | time.Duration](to *T, v T) {
	if v != 0 {
		*to = v
	}
}

func merged[V any](base, over map[string]V) map[string]V {
	out := map[string]V{}
	maps.Copy(out, base)
	maps.Copy(out, over)
	return out
}
