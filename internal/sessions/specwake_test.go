package sessions

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

const wakeGroup = "sdd:t/S-1/kagent/a"

func wakeFixture(t *testing.T) *Service {
	t.Helper()
	pool := storetest.New(t)
	q, err := queue.New(pool, new(store.Clock), queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	projectOf := func(agent string) string {
		switch agent {
		case "kagent/a", "kagent/b":
			return "t"
		case "kagent/other":
			return "u"
		}
		return "global"
	}
	q.SetProjectOf(projectOf)
	s := &Service{o: Options{Pool: pool, Queue: q, ProjectOf: projectOf, CanWrite: func(string, string) bool { return false },
		WakeAgents: []string{"kagent/a", "kagent/b", "kagent/other", "kagent/g"}, RecentWithin: time.Hour, WakeSpawnsPerHour: 3, WakesPerGroupPerHour: 12, WakesPerTenantPerHour: 120}}
	for _, r := range []struct{ id, agent, project, state, age string }{
		{"recent", "kagent/a", "t", "idle", "10 minutes"}, {"old", "kagent/a", "t", "idle", "2 hours"},
		{"gone", "kagent/a", "t", "deleted", "1 minute"}, {"b", "kagent/b", "t", "idle", "1 minute"},
		{"elsewhere", "kagent/a", "u", "idle", "1 minute"},
	} {
		if _, err := pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
			VALUES ($1, $1, $2, $3, $1, '{}', now(), now() - interval '%s', 'console', $4)`, r.age), r.id, r.agent, r.state, r.project); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func wake(t *testing.T, s *Service, group, session, key string) (contract.SpecWakeOut, error) {
	t.Helper()
	return s.SpecWake(t.Context(), contract.SpecWakeIn{Tenant: "t", Agent: "kagent/a", Session: session, Group: group, Text: "<update/>", IdempotencyKey: key})
}

type wakeRun struct {
	ID                int64  `db:"id"`
	ContinueSessionID string `db:"continue_session_id"`
}

func wakeRuns(t *testing.T, s *Service, group string) []wakeRun {
	t.Helper()
	runs, err := store.Many[wakeRun](t.Context(), s.o.Pool, "SELECT id, continue_session_id FROM runs WHERE group_key = $1 ORDER BY id", group)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func finishRuns(t *testing.T, s *Service, session string) {
	t.Helper()
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE runs SET state = 'succeeded', finished_at = now(), session_id = $1", session); err != nil {
		t.Fatal(err)
	}
}

func TestWakeContinuesARecentSessionInTheSubscriptionGroup(t *testing.T) {
	s := wakeFixture(t)
	out, err := wake(t, s, wakeGroup, "recent", "k1")
	if err != nil || out.Disposition != contract.WakeSent {
		t.Fatalf("recent: %+v, %v", out, err)
	}
	runs := wakeRuns(t, s, wakeGroup)
	if len(runs) != 1 || runs[0].ContinueSessionID != "recent" {
		t.Fatalf("runs %+v", runs)
	}
	other := "sdd:t/S-2/kagent/a"
	out, err = wake(t, s, other, "old", "k2")
	if err != nil || out.Disposition != contract.WakeSpawned {
		t.Fatalf("idle 2 h: %+v, %v", out, err)
	}
	if runs := wakeRuns(t, s, other); len(runs) != 1 || runs[0].ContinueSessionID != "" {
		t.Fatalf("runs %+v", runs)
	}
}

func TestWakeJoinsTheGroupsUnfinishedRun(t *testing.T) {
	s := wakeFixture(t)
	if _, err := wake(t, s, wakeGroup, "recent", "k1"); err != nil {
		t.Fatal(err)
	}
	out, err := wake(t, s, wakeGroup, "recent", "k2")
	if err != nil || out.Disposition != contract.WakeJoined {
		t.Fatalf("second wake: %+v, %v", out, err)
	}
	if runs := wakeRuns(t, s, wakeGroup); len(runs) != 1 {
		t.Fatalf("runs %+v", runs)
	}
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE runs SET state = 'running', session_id = 'live'"); err != nil {
		t.Fatal(err)
	}
	out, err = wake(t, s, wakeGroup, "recent", "k3")
	if err != nil || out.Disposition != contract.WakeJoined {
		t.Fatalf("behind the running run: %+v, %v", out, err)
	}
	runs := wakeRuns(t, s, wakeGroup)
	if len(runs) != 2 || runs[1].ContinueSessionID != "live" {
		t.Fatalf("runs %+v", runs)
	}
}

func TestWakeSpawnsOnceForAGoneSessionAndFollowsIt(t *testing.T) {
	s := wakeFixture(t)
	for _, k := range []string{"k1", "k2"} {
		if _, err := wake(t, s, wakeGroup, "gone", k); err != nil {
			t.Fatal(err)
		}
	}
	runs := wakeRuns(t, s, wakeGroup)
	if len(runs) != 1 || runs[0].ContinueSessionID != "" {
		t.Fatalf("runs %+v", runs)
	}
	var prompt string
	if err := s.o.Pool.QueryRow(t.Context(), "SELECT prompt FROM runs WHERE id = $1", runs[0].ID).Scan(&prompt); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, "No live session holds spec S-1, so this run owns it now") || strings.Contains(prompt, "previous session") {
		t.Fatalf("spawn prompt %q", prompt)
	}
	finishRuns(t, s, "recent")
	out, err := wake(t, s, wakeGroup, "", "k3")
	if err != nil || out.Disposition != contract.WakeSent {
		t.Fatalf("after the spawn: %+v, %v", out, err)
	}
	if runs := wakeRuns(t, s, wakeGroup); len(runs) != 2 || runs[1].ContinueSessionID != "recent" {
		t.Fatalf("runs %+v", runs)
	}
}

func TestWakeRefusesOtherAgentsAndProjects(t *testing.T) {
	s := wakeFixture(t)
	for name, in := range map[string]contract.SpecWakeIn{
		"outside wakeAgents":   {Tenant: "t", Agent: "kagent/x", Session: "recent", Group: "sdd:t/S-1/kagent/x"},
		"another project":      {Tenant: "t", Agent: "kagent/other", Session: "", Group: "sdd:t/S-1/kagent/other"},
		"global without grant": {Tenant: "t", Agent: "kagent/g", Session: "", Group: "sdd:t/S-1/kagent/g"},
		"another agent":        {Tenant: "t", Agent: "kagent/a", Session: "b", Group: wakeGroup},
		"session of a project": {Tenant: "t", Agent: "kagent/a", Session: "elsewhere", Group: wakeGroup},
	} {
		in.Text, in.IdempotencyKey = "<update/>", "k-"+name
		want := ops.CodeForbidden
		if name == "outside wakeAgents" {
			want = ops.CodeInvalid
		}
		var e *ops.Error
		if _, err := s.SpecWake(t.Context(), in); !errors.As(err, &e) || e.Code != want {
			t.Errorf("%s: %v", name, err)
		}
	}
	var n int
	if err := s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM runs").Scan(&n); err != nil || n != 0 {
		t.Fatalf("runs %d, %v", n, err)
	}
}

func TestWakeCapsSpawnsPerGroup(t *testing.T) {
	s := wakeFixture(t)
	for i := range 3 {
		if _, err := wake(t, s, wakeGroup, "", fmt.Sprintf("k%d", i)); err != nil {
			t.Fatal(err)
		}
		finishRuns(t, s, "")
	}
	var e *ops.Error
	if _, err := wake(t, s, wakeGroup, "", "k4"); !errors.As(err, &e) || e.Code != ops.CodeLimitReached {
		t.Fatalf("fourth spawn: %v", err)
	}
}

func TestWakeCapsEveryWakeOfAGroup(t *testing.T) {
	s := wakeFixture(t)
	s.o.WakesPerGroupPerHour = 2
	for _, k := range []string{"k1", "k2"} {
		if _, err := wake(t, s, wakeGroup, "recent", k); err != nil {
			t.Fatal(err)
		}
	}
	var e *ops.Error
	if _, err := wake(t, s, wakeGroup, "recent", "k3"); !errors.As(err, &e) || e.Code != ops.CodeLimitReached {
		t.Fatalf("third wake: %v", err)
	}
}
