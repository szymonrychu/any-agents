package kagent_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/queue"
)

func run(prompt string) queue.Run {
	return queue.Run{ID: 1, Title: "title", Agent: agent.String(), Prompt: prompt}
}

func TestStarterStartsOneSessionPerMessageID(t *testing.T) {
	srv, c, _ := fake(t)
	st := kagent.NewStarter(c)
	first, err := st.Start(t.Context(), run("hello"), "run/1/1")
	if err != nil || first.SessionID == "" || first.TurnID == "" {
		t.Fatalf("start: %+v, %v", first, err)
	}
	again, err := st.Start(t.Context(), run("hello"), "run/1/1")
	if err != nil || again != first {
		t.Fatalf("resend: %+v, %v", again, err)
	}
	if n := len(srv.Sessions()); n != 1 {
		t.Fatalf("%d sessions", n)
	}
	if got := srv.Sessions()[0].Name; got != "title" {
		t.Fatalf("session name = %q", got)
	}
}

func TestStarterContinuesTheSessionOfARunAndSendsTheRecoveryText(t *testing.T) {
	srv, c, _ := fake(t)
	st := kagent.NewStarter(c)
	first, err := st.Start(t.Context(), run("hello"), "run/1/1")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the first turn to end", func() bool {
		return len(srv.Turns(first.SessionID)) == 1 && srv.Turns(first.SessionID)[0].State().Terminal()
	})
	follow := run("and then this")
	follow.ID, follow.ContinueSessionID = 2, first.SessionID
	second, err := st.Start(t.Context(), follow, "run/2/1")
	if err != nil || second.SessionID != first.SessionID || second.TurnID == first.TurnID {
		t.Fatalf("continue: %+v, %v", second, err)
	}
	waitFor(t, "the second turn to end", func() bool {
		return len(srv.Turns(first.SessionID)) == 2 && srv.Turns(first.SessionID)[1].State().Terminal()
	})
	rec := run("hello")
	rec.ID, rec.ContinueSessionID, rec.ContinueMessage = 3, first.SessionID, "check the files first"
	if _, err := st.Start(t.Context(), rec, "run/3/2"); err != nil {
		t.Fatal(err)
	}
	var sent []string
	for _, p := range srv.Params("SendMessage") {
		sent = append(sent, string(p))
	}
	if !strings.Contains(sent[len(sent)-1], "check the files first") || strings.Contains(sent[len(sent)-1], "hello") {
		t.Fatalf("the recovery send was %s", sent[len(sent)-1])
	}
}

func TestStarterMapsTheAnswersOfKagentToTheOnesOfTheQueue(t *testing.T) {
	srv, c, _ := fake(t)
	st := kagent.NewStarter(c)
	srv.NoRoomNextSend(1)
	if _, err := st.Start(t.Context(), run("a"), "run/1/1"); !errors.Is(err, queue.ErrNoRoom) {
		t.Fatalf("no room: %v", err)
	}
	srv.NotAcceptNextSend(1)
	if _, err := st.Start(t.Context(), run("a"), "run/1/1"); !errors.Is(err, queue.ErrNotAccepted) {
		t.Fatalf("not accepted: %v", err)
	}
	srv.DropNextResponse("SendMessage")
	if _, err := st.Start(t.Context(), run("a"), "run/1/1"); !errors.Is(err, queue.ErrUnclear) {
		t.Fatalf("lost answer: %v", err)
	}
	// The lost answer started a session; the same id finds it and starts no second one.
	got, err := st.Start(t.Context(), run("a"), "run/1/1")
	if err != nil || got.SessionID == "" || len(srv.Sessions()) != 1 {
		t.Fatalf("after the lost answer: %+v, %v, %d sessions", got, err, len(srv.Sessions()))
	}
	bad := run("a")
	bad.Agent = "not an agent"
	if _, err := st.Start(t.Context(), bad, "run/9/1"); !errors.Is(err, queue.ErrStartInvalid) {
		t.Fatalf("bad agent: %v", err)
	}
	gone := run("a")
	gone.ContinueSessionID = "2f1c6a52-0000-4000-8000-000000000000"
	if _, err := st.Start(t.Context(), gone, "run/8/1"); !errors.Is(err, queue.ErrStartInvalid) {
		t.Fatalf("session gone: %v", err)
	}
}

func TestStarterStopCancelsTheOpenTurnsAndWorksTwice(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { tn.Hang() })
	st := kagent.NewStarter(c)
	s, err := st.Start(t.Context(), run("hang"), "run/1/1")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := st.Stop(t.Context(), run("hang"), s.SessionID); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "the turn to be cancelled", func() bool { return srv.Turns(s.SessionID)[0].State().Terminal() })
	srv.ExpireSession(s.SessionID)
	if err := st.Stop(context.Background(), run("hang"), s.SessionID); err != nil {
		t.Fatalf("stop of a session that is gone: %v", err)
	}
}

func TestCapacitySourceReadsReadinessSlotsAndPools(t *testing.T) {
	srv, c, _ := fake(t)
	srv.AddWorker(worker(wspec{name: "w1", capCPU: 4000, capMem: 8 * gib, capActors: 4, usedActors: 1, usedCPU: 500, usedMem: gib}))
	srv.AddActorTemplate(template("agents", "chat", 500, gib, nil))
	srv.AddAgent(agent, "chat", true)
	other := kagent.AgentRef{Namespace: "agents", Name: "building"}
	srv.AddAgentInfo(fakekagent.AgentInfo{Ref: other, Ready: false, Message: "preparing"})
	srv.AddAgent(kagent.AgentRef{Namespace: "agents", Name: "huge"}, "", true)
	srv.AddActorTemplate(template("agents", "huge", 500, 100*gib, nil))
	srv.AddAgentInfo(fakekagent.AgentInfo{Ref: kagent.AgentRef{Namespace: "agents", Name: "lastgood"}, Ready: false, Revision: "rev-7"})
	srv.AddAgent(kagent.AgentRef{Namespace: "agents", Name: "notemplate"}, "", true)

	cs := kagent.NewCapacitySource(c, map[kagent.AgentRef]kagent.AgentSetup{
		agent:                                   {Template: kagent.TemplateRef{Atespace: "agents", Name: "chat"}},
		other:                                   {Template: kagent.TemplateRef{Atespace: "agents", Name: "chat"}},
		{Namespace: "agents", Name: "huge"}:     {Template: kagent.TemplateRef{Atespace: "agents", Name: "huge"}},
		{Namespace: "agents", Name: "lastgood"}: {Template: kagent.TemplateRef{Atespace: "agents", Name: "chat"}},
		{Namespace: "agents", Name: "missing"}:  {Template: kagent.TemplateRef{Atespace: "agents", Name: "nope"}},
	}, kagent.WithCacheFor(time.Hour))
	ok, err := cs.Agent(t.Context(), "agents/chat")
	if err != nil || !ok.Ready || ok.Pool != "ate-system/default" || ok.FreeSlots != 3 || !ok.CanEverFit {
		t.Fatalf("chat = %+v, %v", ok, err)
	}
	if b, err := cs.Agent(t.Context(), "agents/building"); err != nil || b.Ready {
		t.Fatalf("building = %+v, %v", b, err)
	}
	if g, err := cs.Agent(t.Context(), "agents/lastgood"); err != nil || !g.Ready {
		t.Fatalf("an agent with a good revision starts while a new one is prepared: %+v, %v", g, err)
	}
	if h, err := cs.Agent(t.Context(), "agents/huge"); err != nil || h.CanEverFit {
		t.Fatalf("huge = %+v, %v", h, err)
	}
	if _, err := cs.Agent(t.Context(), "agents/notemplate"); err == nil || !strings.Contains(err.Error(), "template") {
		t.Fatalf("agent without a template: %v", err)
	}
	if _, err := cs.Agent(t.Context(), "agents/missing"); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("template not in kagent: %v", err)
	}
	if ghost, err := cs.Agent(t.Context(), "agents/ghost"); err == nil {
		t.Fatalf("an agent that is not configured was accepted: %+v", ghost)
	}
	pools, err := cs.Pools(t.Context())
	if err != nil || len(pools) != 1 || pools[0].Name != "default" {
		t.Fatalf("pools = %+v, %v", pools, err)
	}
	calls := srv.CallCount("ListSubstrateWorkers")
	_, _ = cs.Agent(t.Context(), "agents/chat")
	if srv.CallCount("ListSubstrateWorkers") != calls {
		t.Fatal("the answer was not cached")
	}
}

func TestCapacitySourceUsesTheConfiguredPool(t *testing.T) {
	srv, c, _ := fake(t)
	srv.AddWorker(worker(wspec{name: "w1", pool: "a", capCPU: 4000, capMem: 8 * gib, capActors: 10}))
	srv.AddWorker(worker(wspec{name: "w2", pool: "b", capCPU: 4000, capMem: 8 * gib, capActors: 2}))
	srv.AddActorTemplate(template("agents", "chat", 500, gib, nil))
	srv.AddAgent(agent, "chat", true)
	cs := kagent.NewCapacitySource(c, map[kagent.AgentRef]kagent.AgentSetup{
		agent: {Template: kagent.TemplateRef{Atespace: "agents", Name: "chat"}, Pool: "ate-system/b"},
	})
	got, err := cs.Agent(t.Context(), "agents/chat")
	if err != nil || got.Pool != "ate-system/b" || got.FreeSlots != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
}
