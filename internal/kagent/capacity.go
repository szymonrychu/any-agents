package kagent

import (
	"context"
	"fmt"
	"math"
	"math/bits"
	"regexp"
	"sort"
	"strings"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
)

// TemplateRef names the substrate ActorTemplate of an agent. Which template an agent uses is in
// Kubernetes objects, not in kagent's API, so the caller supplies it.
type TemplateRef struct {
	Atespace string
	Name     string
}

// Capacity is the room for sessions, per worker pool and agent.
type Capacity struct {
	// Pools are in namespace/name order. A pool is listed for an agent when at least one of its
	// workers matches the worker selector of the agent's template.
	Pools []PoolCapacity
	// MissingTemplates are the agents whose template is not in kagent's inventory; they have no
	// slots in any pool.
	MissingTemplates []AgentRef
	ComputedAt       time.Time
}

// PoolCapacity is one worker pool.
type PoolCapacity struct {
	Namespace string
	Name      string
	// Workers is every worker of the pool; ActiveWorkers those that are registered and ACTIVE,
	// the only ones that take sessions.
	Workers       int
	ActiveWorkers int
	// Agents are in namespace/name order.
	Agents []AgentSlots
}

// AgentSlots is how many sessions of one agent a pool holds. A slot is one session of the size of
// the agent's template, booked as the scheduler books it.
type AgentSlots struct {
	Agent    AgentRef
	Template TemplateRef
	// SessionCPUMillicores and SessionMemoryBytes are the limits of the template.
	SessionCPUMillicores int64
	SessionMemoryBytes   int64
	// BookedMemoryBytes is the memory one session takes from a worker: the limit plus the actor
	// overhead of the worker runtime (the largest over the pool's workers).
	BookedMemoryBytes int64
	// Total is the sessions the active workers hold when empty, Free the sessions that still
	// fit, Used = Total - Free (never below 0).
	Total int64
	Used  int64
	Free  int64
	// NeverFits says that a session of this agent is larger than the capacity of every worker of
	// the pool that is registered and not draining: no waiting changes that. Fits is its opposite.
	NeverFits bool
	Fits      bool
	// Note explains a zero that is not about size.
	Note string
}

// Capacity reads the workers and the actor templates from kagent and computes the room for the
// sessions of the agents (agent -> template). An answer kagent says is short is an error: a
// partial inventory would claim a session can never fit.
func (c *Client) Capacity(ctx context.Context, agents map[AgentRef]TemplateRef) (Capacity, error) {
	var workers []*ateapi.Worker
	token := ""
	var computed time.Time
	for page := 0; page < 10000; page++ {
		res, err := rpc(c, ctx, func(ctx context.Context) (*apiv1.ListSubstrateWorkersResponse, error) {
			return c.system.ListSubstrateWorkers(ctx, &apiv1.ListSubstrateWorkersRequest{Page: &apiv1.PageRequest{Limit: 100, PageToken: token}})
		})
		if err != nil {
			return Capacity{}, err
		}
		if res.GetAteApiError() != "" {
			return Capacity{}, fmt.Errorf("%w: %s", ErrUnavailable, res.GetAteApiError())
		}
		workers = append(workers, res.GetWorkers()...)
		if res.GetComputedAt() != nil {
			computed = res.GetComputedAt().AsTime()
		}
		if token = res.GetPage().GetNextPageToken(); token == "" {
			break
		}
	}
	sum, err := rpc(c, ctx, func(ctx context.Context) (*apiv1.GetSubstrateSummaryResponse, error) {
		return c.system.GetSubstrateSummary(ctx, &apiv1.GetSubstrateSummaryRequest{})
	})
	if err != nil {
		return Capacity{}, err
	}
	if sum.GetAteApiError() != "" {
		return Capacity{}, fmt.Errorf("%w: %s", ErrUnavailable, sum.GetAteApiError())
	}
	out := ComputeCapacity(workers, sum.GetActorTemplates(), agents)
	out.ComputedAt = computed
	return out, nil
}

// ComputeCapacity is the pure part of Capacity.
//
// For one worker and one template with limits (cpu c, memory m), as the substrate scheduler books
// (cmd/ateapi/internal/scheduling, Booking and checkRoom):
//
//	booked memory = m + overhead.memory_bytes + floor(m * overhead.memory_bytes_per_gib / 2^30)
//	slots(capacity, used) = min(
//	    capacity.actors - used.actors,
//	    floor((capacity.cpu - used.cpu) / c)          when c > 0,
//	    floor((capacity.memory - used.memory) / booked) when booked > 0 ),  never below 0
//
// where the overhead is that of the default runtime of the worker's sandbox class. A pool's Total
// is the sum of slots(capacity, 0) and its Free the sum of slots(capacity, allocated), both over
// its registered ACTIVE workers; Used = Total - Free. The allocated amounts already include the
// overhead of the actors the worker hosts.
func ComputeCapacity(workers []*ateapi.Worker, templates []*ateapi.ActorTemplate, agents map[AgentRef]TemplateRef) Capacity {
	byTemplate := map[TemplateRef]*ateapi.ActorTemplate{}
	for _, t := range templates {
		byTemplate[TemplateRef{Atespace: t.GetMetadata().GetAtespace(), Name: t.GetMetadata().GetName()}] = t
	}
	type poolKey struct{ ns, name string }
	pools := map[poolKey][]*ateapi.Worker{}
	for _, w := range workers {
		k := poolKey{w.GetWorkerNamespace(), w.GetWorkerPool()}
		pools[k] = append(pools[k], w)
	}
	keys := make([]poolKey, 0, len(pools))
	for k := range pools {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i].ns < keys[j].ns || keys[i].ns == keys[j].ns && keys[i].name < keys[j].name
	})
	refs := make([]AgentRef, 0, len(agents))
	for a := range agents {
		refs = append(refs, a)
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].String() < refs[j].String() })

	for _, ref := range agents {
		if byTemplate[ref] == nil {
			if t := newestRevision(templates, ref); t != nil {
				byTemplate[ref] = t
			}
		}
	}
	var out Capacity
	for _, a := range refs {
		if byTemplate[agents[a]] == nil {
			out.MissingTemplates = append(out.MissingTemplates, a)
		}
	}
	for _, k := range keys {
		ws := pools[k]
		pc := PoolCapacity{Namespace: k.ns, Name: k.name, Workers: len(ws)}
		for _, w := range ws {
			if schedulable(w) {
				pc.ActiveWorkers++
			}
		}
		for _, a := range refs {
			t := byTemplate[agents[a]]
			if t == nil {
				continue
			}
			// the labels are the worker's own: count the workers of the pool the selector picks
			var selected []*ateapi.Worker
			for _, w := range ws {
				if selects(t.GetWorkerSelector(), w.GetLabels()) {
					selected = append(selected, w)
				}
			}
			if len(selected) > 0 {
				pc.Agents = append(pc.Agents, agentSlots(a, agents[a], t, selected))
			}
		}
		if len(pc.Agents) > 0 {
			out.Pools = append(out.Pools, pc)
		}
	}
	return out
}

func registered(w *ateapi.Worker) bool {
	return w.GetStatus().GetRegisteredEpoch() != 0 && len(w.GetStatus().GetSandboxClasses()) > 0
}

func schedulable(w *ateapi.Worker) bool {
	return registered(w) && w.GetStatus().GetState() == ateapi.WorkerState_WORKER_STATE_ACTIVE
}

// selects reports whether every label of the selector is on the worker; no selector selects all.
func selects(sel *ateapi.Selector, labels map[string]string) bool {
	for k, v := range sel.GetMatchLabels() {
		if got, ok := labels[k]; !ok || got != v {
			return false
		}
	}
	return true
}

func agentSlots(a AgentRef, ref TemplateRef, t *ateapi.ActorTemplate, ws []*ateapi.Worker) AgentSlots {
	lim := t.GetResources().GetLimits()
	s := AgentSlots{
		Agent: a, Template: ref, SessionCPUMillicores: lim.GetCpuMillicores(), SessionMemoryBytes: lim.GetMemoryBytes(),
	}
	candidates, fitting := 0, 0
	for _, w := range ws {
		if !registered(w) || w.GetStatus().GetState() == ateapi.WorkerState_WORKER_STATE_DRAINING {
			continue
		}
		candidates++
		booked, ok := bookedMemory(w, lim)
		s.BookedMemoryBytes = max(s.BookedMemoryBytes, booked)
		capacity := w.GetStatus().GetCapacity()
		if ok && lim.GetCpuMillicores() <= capacity.GetCpuMillicores() && booked <= capacity.GetMemoryBytes() {
			fitting++
		}
		if schedulable(w) {
			s.Total += slots(w, nil, lim)
			s.Free += slots(w, w.GetStatus().GetAllocated(), lim)
		}
	}
	s.Used = max(s.Total-s.Free, 0)
	s.NeverFits = candidates > 0 && fitting == 0
	s.Fits = !s.NeverFits
	if s.Total == 0 && !s.NeverFits && candidates > 0 {
		s.Note = "no registered ACTIVE worker has room: the workers report no actor capacity, or none is active"
	}
	return s
}

// bookedMemory is what one actor of limits lim takes from the worker's memory, with the overhead
// of the worker's default runtime; false when the sum overflows.
func bookedMemory(w *ateapi.Worker, lim *ateapi.Resources) (int64, bool) {
	var oh *ateapi.RuntimeOverhead
	if cls := w.GetStatus().GetSandboxClasses(); len(cls) > 0 {
		oh = cls[0].GetDefaultRuntime().GetActorOverhead()
	}
	m := lim.GetMemoryBytes()
	if oh == nil {
		return m, true
	}
	if m < 0 || oh.GetMemoryBytes() < 0 || oh.GetMemoryBytesPerGib() < 0 {
		return 0, false
	}
	hi, lo := bits.Mul64(uint64(m), uint64(oh.GetMemoryBytesPerGib()))
	if hi>>30 != 0 {
		return 0, false
	}
	scaled := hi<<34 | lo>>30
	total := uint64(m) + uint64(oh.GetMemoryBytes()) + scaled
	if scaled > math.MaxInt64 || total > math.MaxInt64 || total < scaled {
		return 0, false
	}
	return int64(total), true
}

// slots is how many actors of limits lim fit on the worker with `used` allocated (nil: nothing).
func slots(w *ateapi.Worker, used *ateapi.WorkerResources, lim *ateapi.Resources) int64 {
	capacity := w.GetStatus().GetCapacity()
	booked, ok := bookedMemory(w, lim)
	if !ok {
		return 0
	}
	n := int64(capacity.GetActors()) - int64(used.GetActors())
	if c := lim.GetCpuMillicores(); c > 0 {
		n = min(n, max(capacity.GetCpuMillicores()-used.GetCpuMillicores(), 0)/c)
	}
	if booked > 0 {
		n = min(n, max(capacity.GetMemoryBytes()-used.GetMemoryBytes(), 0)/booked)
	}
	return max(n, 0)
}

var revisionSuffix = regexp.MustCompile(`\A-[0-9a-f]{12}\z`)

// newestRevision finds the actor template kagent made for ref: kagent names it <name>-<revision>
// (12 hex digits) and keeps the older revisions, so the newest live one is the current one.
func newestRevision(templates []*ateapi.ActorTemplate, ref TemplateRef) *ateapi.ActorTemplate {
	var best *ateapi.ActorTemplate
	for _, t := range templates {
		m := t.GetMetadata()
		rest, ok := strings.CutPrefix(m.GetName(), ref.Name)
		if !ok || m.GetAtespace() != ref.Atespace || m.GetDeleteTime() != nil || !revisionSuffix.MatchString(rest) {
			continue
		}
		if best == nil || m.GetCreateTime().AsTime().After(best.GetMetadata().GetCreateTime().AsTime()) {
			best = t
		}
	}
	return best
}
