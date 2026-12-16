package kagent_test

import (
	"errors"
	"testing"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
)

const gib = int64(1) << 30

type wspec struct {
	name, ns, pool string
	labels         map[string]string
	state          ateapi.WorkerState
	capCPU, capMem int64
	capActors      int32
	usedCPU        int64
	usedMem        int64
	usedActors     int32
	overhead       *ateapi.RuntimeOverhead
	unregistered   bool
}

func worker(w wspec) *ateapi.Worker {
	if w.ns == "" {
		w.ns = "ate-system"
	}
	if w.pool == "" {
		w.pool = "default"
	}
	if w.state == ateapi.WorkerState_WORKER_STATE_UNSPECIFIED {
		w.state = ateapi.WorkerState_WORKER_STATE_ACTIVE
	}
	st := &ateapi.WorkerStatus{
		State:           w.state,
		Capacity:        &ateapi.WorkerResources{CpuMillicores: w.capCPU, MemoryBytes: w.capMem, Actors: w.capActors},
		Allocated:       &ateapi.WorkerResources{CpuMillicores: w.usedCPU, MemoryBytes: w.usedMem, Actors: w.usedActors},
		RegisteredEpoch: 1,
		SandboxClasses: []*ateapi.WorkerSandboxClass{{
			SandboxClass: "microvm", DefaultRuntime: &ateapi.WorkerSandboxRuntime{ActorOverhead: w.overhead},
		}},
	}
	if w.unregistered {
		st.RegisteredEpoch = 0
	}
	return &ateapi.Worker{
		Metadata: &ateapi.ResourceMetadata{Name: w.name}, WorkerNamespace: w.ns, WorkerPool: w.pool, WorkerPod: w.name + "-pod",
		NodeName: "node-1", Labels: w.labels, Status: st,
	}
}

func template(atespace, name string, cpu, mem int64, selector map[string]string) *ateapi.ActorTemplate {
	t := &ateapi.ActorTemplate{
		Metadata:  &ateapi.ResourceMetadata{Atespace: atespace, Name: name},
		Resources: &ateapi.ResourceRequirements{Limits: &ateapi.Resources{CpuMillicores: cpu, MemoryBytes: mem}},
	}
	if selector != nil {
		t.WorkerSelector = &ateapi.Selector{MatchLabels: selector}
	}
	return t
}

var (
	chatTpl   = kagent.TemplateRef{Atespace: "agents", Name: "chat"}
	chatAgent = kagent.AgentRef{Namespace: "agents", Name: "chat"}
)

func one(t *testing.T, c kagent.Capacity) (kagent.PoolCapacity, kagent.AgentSlots) {
	t.Helper()
	if len(c.Pools) != 1 || len(c.Pools[0].Agents) != 1 {
		t.Fatalf("capacity = %+v", c)
	}
	return c.Pools[0], c.Pools[0].Agents[0]
}

func TestCapacityCountsSlotsFromCapacityAndAllocation(t *testing.T) {
	w := worker(wspec{name: "w1", capCPU: 4000, capMem: 8 * gib, capActors: 10, usedCPU: 1000, usedMem: 2 * gib, usedActors: 1})
	c := kagent.ComputeCapacity([]*ateapi.Worker{w}, []*ateapi.ActorTemplate{template("agents", "chat", 500, gib, nil)},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	pool, a := one(t, c)
	// empty worker: min(10 actors, 4000/500 = 8 cpu, 8 GiB / 1 GiB = 8 mem) = 8; with load: min(9, 6, 6) = 6
	if a.Total != 8 || a.Free != 6 || a.Used != 2 || a.NeverFits || !a.Fits || pool.Workers != 1 || pool.ActiveWorkers != 1 ||
		pool.Namespace != "ate-system" || pool.Name != "default" || a.SessionCPUMillicores != 500 || a.SessionMemoryBytes != gib {
		t.Fatalf("pool %+v slots %+v", pool, a)
	}
}

func TestCapacityCountsTheActorOverhead(t *testing.T) {
	// limit 1 GiB + 256 MiB fixed + 100 MiB per GiB of limit = 1 GiB + 356 MiB booked per actor
	oh := &ateapi.RuntimeOverhead{MemoryBytes: 256 << 20, MemoryBytesPerGib: 100 << 20}
	w := worker(wspec{name: "w1", capCPU: 100000, capMem: 8 * gib, capActors: 100, overhead: oh})
	c := kagent.ComputeCapacity([]*ateapi.Worker{w}, []*ateapi.ActorTemplate{template("agents", "chat", 100, gib, nil)},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	_, a := one(t, c)
	booked := gib + 356<<20
	if a.BookedMemoryBytes != booked || a.Total != 8*gib/booked || a.Total != 5 {
		t.Fatalf("slots %+v, want booked %d and 5 slots", a, booked)
	}
}

func TestCapacityOverheadRoundsDownPerGiB(t *testing.T) {
	// a 512 MiB limit adds half of memory_bytes_per_gib
	oh := &ateapi.RuntimeOverhead{MemoryBytesPerGib: 100 << 20}
	w := worker(wspec{name: "w1", capCPU: 1000, capMem: gib, capActors: 100, overhead: oh})
	c := kagent.ComputeCapacity([]*ateapi.Worker{w}, []*ateapi.ActorTemplate{template("agents", "chat", 0, gib/2, nil)},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	_, a := one(t, c)
	if a.BookedMemoryBytes != gib/2+50<<20 {
		t.Fatalf("booked = %d", a.BookedMemoryBytes)
	}
}

func TestCapacityActorCountCanBeTheLimit(t *testing.T) {
	w := worker(wspec{name: "w1", capCPU: 100000, capMem: 100 * gib, capActors: 3, usedActors: 2})
	c := kagent.ComputeCapacity([]*ateapi.Worker{w}, []*ateapi.ActorTemplate{template("agents", "chat", 100, gib, nil)},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	_, a := one(t, c)
	if a.Total != 3 || a.Free != 1 || a.Used != 2 {
		t.Fatalf("slots = %+v", a)
	}
}

func TestCapacityOvercommittedWorkerHasNoFreeSlots(t *testing.T) {
	w := worker(wspec{name: "w1", capCPU: 4000, capMem: 8 * gib, capActors: 10, usedCPU: 5000, usedMem: 9 * gib, usedActors: 4})
	c := kagent.ComputeCapacity([]*ateapi.Worker{w}, []*ateapi.ActorTemplate{template("agents", "chat", 500, gib, nil)},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	_, a := one(t, c)
	if a.Free != 0 || a.Used != a.Total || a.Total != 8 {
		t.Fatalf("slots = %+v", a)
	}
}

func TestCapacityNeverFitsWhenTheSessionIsLargerThanEveryWorker(t *testing.T) {
	ws := []*ateapi.Worker{
		worker(wspec{name: "w1", capCPU: 4000, capMem: 8 * gib, capActors: 10}),
		worker(wspec{name: "w2", capCPU: 4000, capMem: 8 * gib, capActors: 10, state: ateapi.WorkerState_WORKER_STATE_UNAVAILABLE}),
	}
	c := kagent.ComputeCapacity(ws, []*ateapi.ActorTemplate{template("agents", "chat", 500, 16*gib, nil)},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	_, a := one(t, c)
	if !a.NeverFits || a.Fits || a.Total != 0 || a.Free != 0 {
		t.Fatalf("slots = %+v", a)
	}
	// too much cpu is the same
	c = kagent.ComputeCapacity(ws, []*ateapi.ActorTemplate{template("agents", "chat", 8000, gib, nil)},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	if _, a = one(t, c); !a.NeverFits {
		t.Fatalf("cpu: slots = %+v", a)
	}
}

func TestCapacityFitsWhenOneWorkerIsBigEnoughEvenIfItIsDown(t *testing.T) {
	ws := []*ateapi.Worker{
		worker(wspec{name: "small", capCPU: 1000, capMem: 2 * gib, capActors: 10}),
		worker(wspec{name: "big", capCPU: 8000, capMem: 32 * gib, capActors: 10, state: ateapi.WorkerState_WORKER_STATE_UNAVAILABLE}),
	}
	c := kagent.ComputeCapacity(ws, []*ateapi.ActorTemplate{template("agents", "chat", 500, 16*gib, nil)},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	pool, a := one(t, c)
	if a.NeverFits || !a.Fits || a.Total != 0 || a.Free != 0 || pool.Workers != 2 || pool.ActiveWorkers != 1 {
		t.Fatalf("pool %+v slots %+v", pool, a)
	}
}

func TestCapacityIgnoresDrainingAndUnregisteredWorkers(t *testing.T) {
	ws := []*ateapi.Worker{
		worker(wspec{name: "draining", capCPU: 64000, capMem: 64 * gib, capActors: 10, state: ateapi.WorkerState_WORKER_STATE_DRAINING}),
		worker(wspec{name: "fresh", capCPU: 64000, capMem: 64 * gib, capActors: 10, unregistered: true}),
		worker(wspec{name: "small", capCPU: 1000, capMem: 2 * gib, capActors: 10}),
	}
	c := kagent.ComputeCapacity(ws, []*ateapi.ActorTemplate{template("agents", "chat", 500, 16*gib, nil)},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	_, a := one(t, c)
	if !a.NeverFits || a.Total != 0 {
		t.Fatalf("slots = %+v: only the small registered worker counts", a)
	}
}

func TestCapacitySelectsPoolsByTheTemplateSelector(t *testing.T) {
	ws := []*ateapi.Worker{
		worker(wspec{name: "a1", pool: "cpu", labels: map[string]string{"tier": "cpu"}, capCPU: 4000, capMem: 8 * gib, capActors: 10}),
		worker(wspec{name: "b1", pool: "gpu", labels: map[string]string{"tier": "gpu", "zone": "x"}, capCPU: 4000, capMem: 8 * gib, capActors: 10}),
		worker(wspec{name: "b2", pool: "gpu", labels: map[string]string{"tier": "gpu", "zone": "x"}, capCPU: 4000, capMem: 8 * gib, capActors: 10}),
	}
	c := kagent.ComputeCapacity(ws, []*ateapi.ActorTemplate{template("agents", "chat", 500, gib, map[string]string{"tier": "gpu"})},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	pool, a := one(t, c)
	if pool.Name != "gpu" || pool.Workers != 2 || a.Total != 16 {
		t.Fatalf("pool %+v slots %+v", pool, a)
	}
	// no selector: every pool, in name order
	c = kagent.ComputeCapacity(ws, []*ateapi.ActorTemplate{template("agents", "chat", 500, gib, nil)},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	if len(c.Pools) != 2 || c.Pools[0].Name != "cpu" || c.Pools[1].Name != "gpu" {
		t.Fatalf("pools = %+v", c.Pools)
	}
}

func TestCapacityNamesAgentsWhoseTemplateIsUnknown(t *testing.T) {
	ws := []*ateapi.Worker{worker(wspec{name: "w1", capCPU: 4000, capMem: 8 * gib, capActors: 10})}
	other := kagent.AgentRef{Namespace: "agents", Name: "other"}
	c := kagent.ComputeCapacity(ws, []*ateapi.ActorTemplate{template("agents", "chat", 500, gib, nil)},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl, other: {Atespace: "agents", Name: "gone"}})
	if len(c.MissingTemplates) != 1 || c.MissingTemplates[0] != other || len(c.Pools) != 1 {
		t.Fatalf("capacity = %+v", c)
	}
}

func TestCapacityOfAWorkerWithNoActorCapacityIsZeroNotNeverFits(t *testing.T) {
	ws := []*ateapi.Worker{worker(wspec{name: "w1", capCPU: 4000, capMem: 8 * gib})}
	c := kagent.ComputeCapacity(ws, []*ateapi.ActorTemplate{template("agents", "chat", 500, gib, nil)},
		map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	_, a := one(t, c)
	if a.Total != 0 || a.NeverFits || a.Note == "" {
		t.Fatalf("slots = %+v", a)
	}
}

func TestCapacityReadsWorkersAndTemplatesFromKagent(t *testing.T) {
	srv, c, clk := fake(t)
	srv.PageSize = 2
	for i, n := range []string{"w1", "w2", "w3", "w4", "w5"} {
		srv.AddWorker(worker(wspec{name: n, capCPU: 4000, capMem: 8 * gib, capActors: 10, usedActors: int32(i % 2), usedCPU: int64(i%2) * 500, usedMem: int64(i%2) * gib}))
	}
	srv.AddActorTemplate(template("agents", "chat", 500, gib, nil))
	got, err := c.Capacity(t.Context(), map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl})
	if err != nil {
		t.Fatal(err)
	}
	pool, a := one(t, got)
	if pool.Workers != 5 || a.Total != 40 || a.Free != 38 || !got.ComputedAt.Equal(clk.Now()) || srv.CallCount("ListSubstrateWorkers") != 3 {
		t.Fatalf("pool %+v slots %+v computed %v calls %d", pool, a, got.ComputedAt, srv.CallCount("ListSubstrateWorkers"))
	}
}

func TestCapacityRefusesAnAnswerThatKagentSaysIsShort(t *testing.T) {
	srv, c, _ := fake(t)
	srv.AddWorker(worker(wspec{name: "w1", capCPU: 4000, capMem: 8 * gib, capActors: 10}))
	srv.SetATEError("ate-api could not list workers")
	if _, err := c.Capacity(t.Context(), nil); !errors.Is(err, kagent.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestActorOfSessionReportsStateWorkerAndCrash(t *testing.T) {
	srv, c, clk := fake(t)
	srv.AddWorker(worker(wspec{name: "w1", pool: "p1", capCPU: 4000, capMem: 8 * gib, capActors: 10}))
	srv.OnTurn(func(tn fakekagent.Turn) { tn.Hang() })
	st, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	if err != nil {
		t.Fatal(err)
	}
	srv.AssignActor(st.SessionID, "w1")
	a, err := c.ActorOfSession(t.Context(), st.SessionID, "agents")
	if err != nil {
		t.Fatal(err)
	}
	if a.State != kagent.ActorRunning || a.Name != kagent.ActorName(st.SessionID) || a.Worker == nil || a.Worker.Name != "w1" || a.Worker.Pool != "p1" || a.Worker.Pod != "w1-pod" {
		t.Fatalf("running actor = %+v", a)
	}
	clk.Advance(time.Hour)
	srv.CrashActor(st.SessionID, "out of memory")
	a, err = c.ActorOfSession(t.Context(), st.SessionID, "")
	if err != nil || a.State != kagent.ActorCrashed || a.CrashMessage != "out of memory" || !a.CrashedAt.Equal(clk.Now()) || a.Worker != nil {
		t.Fatalf("crashed actor = %+v err %v", a, err)
	}
	if _, err = c.RevertSession(t.Context(), st.SessionID); err != nil {
		t.Fatal(err)
	}
	if a, err = c.ActorOfSession(t.Context(), st.SessionID, "agents"); err != nil || a.State != kagent.ActorSuspended || a.CrashMessage != "" {
		t.Fatalf("reverted actor = %+v err %v", a, err)
	}
}

func TestActorOfSessionFindsItAcrossPagesAndSaysWhenThereIsNone(t *testing.T) {
	srv, c, _ := fake(t)
	srv.PageSize = 2
	var last string
	for i := 0; i < 5; i++ {
		st, err := c.StartTurn(t.Context(), agent, "m-"+string(rune('a'+i)), "hi", "")
		if err != nil {
			t.Fatal(err)
		}
		last = st.SessionID
	}
	a, err := c.ActorOfSession(t.Context(), last, "")
	if err != nil || a.Name != kagent.ActorName(last) || a.UID == "" {
		t.Fatalf("actor %+v err %v", a, err)
	}
	if _, err = c.ActorOfSession(t.Context(), "5f2a4c3e-0000-4000-8000-000000000000", "agents"); !errors.Is(err, kagent.ErrSessionGone) {
		t.Fatalf("no actor: %v", err)
	}
	srv.SetATEError("ate-api could not list actors")
	if _, err = c.ActorOfSession(t.Context(), "5f2a4c3e-0000-4000-8000-000000000000", ""); !errors.Is(err, kagent.ErrUnavailable) {
		t.Fatalf("short answer: %v", err)
	}
	if _, err = c.ActorOfSession(t.Context(), "nope", ""); !errors.Is(err, kagent.ErrInvalid) {
		t.Fatalf("bad id: %v", err)
	}
}

func TestCapacityOfAPoolWithWorkersOfDifferentLabelsCountsOnlyTheSelectedOnes(t *testing.T) {
	big := func(name, tier string) *ateapi.Worker {
		return worker(wspec{name: name, pool: "mixed", labels: map[string]string{"tier": tier}, capCPU: 4000, capMem: 8 * gib, capActors: 10})
	}
	// the first worker of the pool is not selected, the other two are
	ws := []*ateapi.Worker{big("w1", "cpu"), big("w2", "gpu"), big("w3", "gpu")}
	agents := map[kagent.AgentRef]kagent.TemplateRef{chatAgent: chatTpl}
	c := kagent.ComputeCapacity(ws, []*ateapi.ActorTemplate{template("agents", "chat", 500, gib, map[string]string{"tier": "gpu"})}, agents)
	pool, a := one(t, c)
	if pool.Name != "mixed" || pool.Workers != 3 || a.Total != 16 || a.Free != 16 {
		t.Fatalf("pool %+v slots %+v", pool, a)
	}
	// no worker of the pool carries the label: the pool is not listed
	c = kagent.ComputeCapacity(ws, []*ateapi.ActorTemplate{template("agents", "chat", 500, gib, map[string]string{"tier": "tpu"})}, agents)
	if len(c.Pools) != 0 {
		t.Fatalf("pools = %+v", c.Pools)
	}
}
