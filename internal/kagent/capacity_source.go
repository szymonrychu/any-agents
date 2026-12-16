package kagent

import (
	"context"
	"fmt"
	"time"

	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/ttl"
)

// AgentSetup is what kagent's API does not say about an agent: the actor template its sessions use
// (so the slots can be computed) and, optionally, the worker pool (namespace/name) they count
// against. Without a pool the one with the most free slots is used.
type AgentSetup struct {
	Template TemplateRef
	Pool     string
}

// CapacitySource is the queue.Capacity over a Client. It reads the agents and the substrate
// inventory at most once per cache period, however many runs the dispatcher looks at.
type CapacitySource struct {
	c      *Client
	agents map[AgentRef]AgentSetup
	ttl    time.Duration
	now    func() time.Time

	// cache is created on first use, after the options set ttl and now.
	cache *ttl.Cache[*snapshot]
}

var _ queue.Capacity = (*CapacitySource)(nil)

type snapshot struct {
	at       time.Time
	agents   map[AgentRef]AgentInfo
	capacity Capacity
}

// CapacityOption changes a CapacitySource.
type CapacityOption func(*CapacitySource)

// WithCacheFor sets how long an answer of kagent is reused (default 2 s).
func WithCacheFor(d time.Duration) CapacityOption { return func(s *CapacitySource) { s.ttl = d } }

// NewCapacitySource returns the source for the configured agents.
func NewCapacitySource(c *Client, agents map[AgentRef]AgentSetup, opts ...CapacityOption) *CapacitySource {
	s := &CapacitySource{c: c, agents: agents, ttl: 2 * time.Second, now: time.Now}
	for _, o := range opts {
		o(s)
	}
	s.cache = &ttl.Cache[*snapshot]{TTL: s.ttl, Now: s.now}
	return s
}

func (s *CapacitySource) read(ctx context.Context) (*snapshot, error) {
	return s.cache.Get(ctx, s.load)
}

// load reads kagent; it holds no lock, and callers that arrive meanwhile share its result.
func (s *CapacitySource) load(ctx context.Context) (*snapshot, error) {
	list, err := s.c.ListAgents(ctx)
	if err != nil {
		return nil, err
	}
	templates := make(map[AgentRef]TemplateRef, len(s.agents))
	for a, setup := range s.agents {
		templates[a] = setup.Template
	}
	capacity, err := s.c.Capacity(ctx, templates)
	if err != nil {
		return nil, err
	}
	snap := &snapshot{at: s.now(), agents: make(map[AgentRef]AgentInfo, len(list)), capacity: capacity}
	for _, a := range list {
		snap.agents[a.Ref] = a
	}
	return snap, nil
}

// Agents returns the agents kagent lists, as of the last read.
func (s *CapacitySource) Agents(ctx context.Context) ([]AgentInfo, error) {
	snap, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AgentInfo, 0, len(snap.agents))
	for _, a := range snap.agents {
		out = append(out, a)
	}
	return out, nil
}

// Pools returns the worker pools with their slots, as of the last read.
func (s *CapacitySource) Pools(ctx context.Context) ([]PoolCapacity, error) {
	snap, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	return snap.capacity.Pools, nil
}

// PoolOf names the pool (namespace/name) an agent's sessions count against, empty when none is known.
func (s *CapacitySource) PoolOf(ctx context.Context, agent AgentRef) string {
	snap, err := s.read(ctx)
	if err != nil {
		return ""
	}
	pool, _, _ := s.pick(snap, agent)
	return pool
}

// pick finds the pool and the slots of an agent.
func (s *CapacitySource) pick(snap *snapshot, agent AgentRef) (pool string, slots AgentSlots, found bool) {
	for _, p := range snap.capacity.Pools {
		name := p.Namespace + "/" + p.Name
		if want := s.agents[agent].Pool; want != "" && want != name {
			continue
		}
		for _, a := range p.Agents {
			if a.Agent == agent && (!found || a.Free > slots.Free) {
				pool, slots, found = name, a, true
			}
		}
	}
	return pool, slots, found
}

// Agent implements queue.Capacity. An agent kagent does not list is not ready. An agent that is not
// in the setup, or whose template kagent does not know, is an error: its slots cannot be computed,
// and saying "no room" or "too large" would be a guess.
func (s *CapacitySource) Agent(ctx context.Context, name string) (queue.AgentCapacity, error) {
	ref, err := ParseAgentRef(name)
	if err != nil {
		return queue.AgentCapacity{}, err
	}
	if _, ok := s.agents[ref]; !ok {
		return queue.AgentCapacity{}, fmt.Errorf("agent %s has no actor template in the agents setting, so its slots are not known", ref)
	}
	snap, err := s.read(ctx)
	if err != nil {
		return queue.AgentCapacity{}, err
	}
	for _, m := range snap.capacity.MissingTemplates {
		if m == ref {
			t := s.agents[ref].Template
			return queue.AgentCapacity{}, fmt.Errorf("the actor template %s/%s of agent %s is not known to kagent", t.Atespace, t.Name, ref)
		}
	}
	out := queue.AgentCapacity{Ready: snap.agents[ref].Startable(), CanEverFit: true}
	if pool, slots, ok := s.pick(snap, ref); ok {
		out.Pool, out.FreeSlots, out.CanEverFit = pool, int(slots.Free), !slots.NeverFits
	}
	return out, nil
}
