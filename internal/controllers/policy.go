package controllers

import (
	"fmt"
	"sort"
	"time"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/queue"
)

// DefaultPolicyName is the RunPolicy that sets what the queue does for every agent: the hold
// window, silence, attempts and pauses. Limits and quotas come from the policies that rules and
// schedules name, for the agent of the rule.
const DefaultPolicyName = "default"

// PolicySource is what the wiring takes the limits of the queue from. queue.New takes a
// queue.Policy once, so a change of a RunPolicy reaches the queue when the service is built
// again with Policy().
type PolicySource interface {
	Policy() queue.Policy
}

// RunSettings are the settings of one run that a RunPolicy gives: they go into the call that
// queues it.
type RunSettings struct {
	Priority int
	// Hold is the grouping window of the run; nil leaves it to the queue.
	Hold *queue.HoldPolicy
}

// Settings returns what the policy of that name sets for a run. An empty or unknown name sets nothing.
func (c *Controllers) Settings(policy string) RunSettings {
	p, ok := c.RunPolicy(policy)
	if !ok {
		return RunSettings{}
	}
	var s RunSettings
	if p.Spec.Priority != nil {
		s.Priority = int(*p.Spec.Priority)
	}
	quiet, qok := duration(p.Spec.HoldWindow)
	max, mok := duration(p.Spec.HoldMaxWait)
	if qok || mok {
		if !mok {
			max = queue.DefaultPolicy().Hold.Max
		}
		if !qok {
			quiet = queue.DefaultPolicy().Hold.Quiet
		}
		s.Hold = &queue.HoldPolicy{Quiet: quiet, Max: max}
	}
	return s
}

func duration(d *v1alpha1.Duration) (time.Duration, bool) {
	if d == nil {
		return 0, false
	}
	v, err := d.Parse()
	return v, err == nil && v > 0
}

var _ PolicySource = (*Controllers)(nil)

// Policy builds the policy of the queue from the RunPolicies in the cache.
func (c *Controllers) Policy() queue.Policy {
	p := queue.Policy{AgentLimits: map[string]int{}, Quotas: map[string]queue.Quota{}}
	if d, ok := c.RunPolicy(DefaultPolicyName); ok {
		applyDefaults(&p, d.Spec)
	}
	for agent, names := range c.agentPolicies() {
		for _, name := range names {
			pol, ok := c.RunPolicy(name)
			if !ok || name == DefaultPolicyName {
				continue
			}
			if n := pol.Spec.Concurrency; n != nil && n.PerAgent != nil && *n.PerAgent > 0 {
				if cur, set := p.AgentLimits[agent]; !set || int(*n.PerAgent) < cur {
					p.AgentLimits[agent] = int(*n.PerAgent)
				}
			}
			if q, ok := strictestGroupQuota(pol.Spec); ok {
				if cur, set := p.Quotas[agent]; !set || slower(q, cur) {
					p.Quotas[agent] = q
				}
			}
		}
	}
	return p
}

func applyDefaults(p *queue.Policy, s v1alpha1.RunPolicySpec) {
	if v, ok := duration(s.HoldWindow); ok {
		p.Hold.Quiet = v
	}
	if v, ok := duration(s.HoldMaxWait); ok {
		p.Hold.Max = v
	}
	if v, ok := duration(s.SilentAfter); ok {
		p.Recovery.SilentAfter = v
	}
	if s.MaxAttempts != nil && *s.MaxAttempts > 0 {
		p.Recovery.MaxAttempts = int(*s.MaxAttempts)
	}
	if s.Retry != nil {
		if v, ok := duration(s.Retry.Backoff); ok {
			p.Recovery.Backoff, p.NotAcceptedBackoff = v, v
		}
		if v, ok := duration(s.Retry.MaxBackoff); ok {
			p.NotAcceptedMax = v
		}
	}
	if p.NotAcceptedMax != 0 && p.NotAcceptedBackoff > p.NotAcceptedMax {
		p.NotAcceptedMax = p.NotAcceptedBackoff
	}
}

// strictestGroupQuota picks the quota of scope Group that allows the fewest runs per time.
func strictestGroupQuota(s v1alpha1.RunPolicySpec) (queue.Quota, bool) {
	var best queue.Quota
	found := false
	for _, q := range s.Quotas {
		if q.Scope != v1alpha1.QuotaGroup {
			continue
		}
		window, ok := duration(&q.Per)
		if !ok || q.Max < 1 {
			continue
		}
		cand := queue.Quota{Max: int(q.Max), Window: window}
		if !found || slower(cand, best) {
			best, found = cand, true
		}
	}
	return best, found
}

// slower reports whether a allows fewer runs per time than b.
func slower(a, b queue.Quota) bool {
	return float64(a.Max)/a.Window.Seconds() < float64(b.Max)/b.Window.Seconds()
}

// agentPolicies lists, for each agent as the queue names it (namespace/name), the RunPolicies
// that the rules of webhooks and the schedules name for it.
func (c *Controllers) agentPolicies() map[string][]string {
	out := map[string][]string{}
	add := func(agent string, ref *v1alpha1.PolicyReference) {
		if ref == nil || agent == "" {
			return
		}
		key := c.AgentNamespace + "/" + agent
		for _, n := range out[key] {
			if n == ref.Name {
				return
			}
		}
		out[key] = append(out[key], ref.Name)
	}
	for _, w := range all[v1alpha1.Webhook](c, "webhooks") {
		for _, r := range w.Spec.Rules {
			add(r.Agent, r.PolicyRef)
		}
	}
	for _, s := range c.Schedules() {
		add(s.Spec.Agent, s.Spec.PolicyRef)
	}
	for _, names := range out {
		sort.Strings(names)
	}
	return out
}

// notApplied says what a RunPolicy asks for that the queue cannot do.
func notApplied(name string, s v1alpha1.RunPolicySpec) []string {
	var out []string
	if name == DefaultPolicyName {
		if s.Concurrency != nil && (s.Concurrency.PerAgent != nil || s.Concurrency.PerGroup != nil) || len(s.Quotas) > 0 {
			out = append(out, "the policy named default sets the service-wide hold, retry, silence and attempts only: its concurrency and quotas are not applied")
		}
		return out
	}
	if s.Concurrency != nil && s.Concurrency.PerGroup != nil && *s.Concurrency.PerGroup > 1 {
		out = append(out, fmt.Sprintf("concurrency.perGroup %d is not applied: the queue runs one run of a group at a time", *s.Concurrency.PerGroup))
	}
	groups := 0
	for _, q := range s.Quotas {
		if q.Scope != v1alpha1.QuotaGroup {
			out = append(out, fmt.Sprintf("a quota of scope %s is not applied: the queue counts runs per group only", q.Scope))
			continue
		}
		groups++
	}
	if groups > 1 {
		out = append(out, "only the strictest quota of scope Group is applied")
	}
	return out
}
