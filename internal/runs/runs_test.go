package runs_test

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/events"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/runs"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

func person(subject string) context.Context {
	return ops.WithActor(context.Background(), ops.Actor{Subject: subject, Name: subject, Kind: ops.ActorPerson, Via: ops.ViaAPI, Roles: []ops.Role{ops.RoleAdmin}})
}

var agent = contract.AgentRef{Namespace: "kagent", Name: "implementor"}

func newEnv(t *testing.T, p queue.Policy) (*runs.Service, *queue.Service, *store.Clock, func(string, ...any)) {
	t.Helper()
	pool := storetest.New(t)
	clock := &store.Clock{}
	q, err := queue.New(pool, clock, p, transcript.Mask)
	if err != nil {
		t.Fatal(err)
	}
	svc := runs.New(runs.Options{Queue: q, Pool: pool, Clock: clock, Mask: transcript.Mask, Agents: map[string]bool{"kagent/implementor": true, "kagent/reviewer": true}})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	return svc, q, clock, exec
}

func code(err error) ops.Code {
	if err == nil {
		return ""
	}
	e, _ := ops.FromError(err)
	return e.Code
}

func TestARunShowsWhatKindOfActorMadeIt(t *testing.T) {
	for subject, want := range map[string]ops.ActorKind{"webhook:github": ops.ActorSystem, "schedule:nightly": ops.ActorSystem, "session:s1": ops.ActorAgent,
		store.System.Subject: ops.ActorSystem, "alice": ops.ActorPerson} {
		if got := runs.ToRun(queue.Run{CreatedBy: subject}, queue.NoMask).CreatedBy; got.Kind != want || got.Subject != subject {
			t.Errorf("%s = %+v, want %s", subject, got, want)
		}
	}
}

func TestRunCreateQueuesARunAndTheSameKeyGivesTheSameRun(t *testing.T) {
	svc, _, _, _ := newEnv(t, queue.Policy{})
	ctx := person("alice")
	in := contract.RunCreateIn{Agent: agent, Prompt: "fix the build", IdempotencyKey: "k1", Project: "infra"}
	first, err := svc.RunCreate(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if first.State != contract.RunQueued || first.Agent != agent || first.Source != contract.SourceManual || first.CreatedBy.Subject != "alice" ||
		first.Project != "infra" || first.Title != "fix the build" || first.MaxAttempts != 3 {
		t.Fatalf("run = %+v", first)
	}
	again, err := svc.RunCreate(ctx, in)
	if err != nil || again.ID != first.ID {
		t.Fatalf("same key: %+v, %v", again, err)
	}
	other := in
	other.Prompt = "something else"
	if _, err := svc.RunCreate(ctx, other); code(err) != ops.CodeConflict {
		t.Fatalf("same key and other input: %v", err)
	}
	third, err := svc.RunCreate(person("bob"), in)
	if err != nil || third.ID == first.ID {
		t.Fatalf("the key of another actor must not match: %+v, %v", third, err)
	}
	list, err := svc.RunList(ctx, contract.RunListIn{})
	if err != nil || len(list.Items) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
}

func TestRunCreateValidatesTheAgentAndTheSource(t *testing.T) {
	svc, _, _, _ := newEnv(t, queue.Policy{})
	ctx := person("alice")
	if _, err := svc.RunCreate(ctx, contract.RunCreateIn{Agent: contract.AgentRef{Namespace: "Bad Ns", Name: "x"}, Prompt: "p"}); code(err) != ops.CodeInvalid {
		t.Fatalf("bad agent: %v", err)
	}
	if _, err := svc.RunCreate(ctx, contract.RunCreateIn{Agent: agent}); code(err) != ops.CodeInvalid {
		t.Fatalf("empty prompt: %v", err)
	}
	r, err := svc.RunCreate(ctx, contract.RunCreateIn{Agent: agent, Prompt: "p", ParentSessionID: "s1"})
	if err != nil || r.Source != contract.SourceSession || r.ParentSessionID != "s1" {
		t.Fatalf("run = %+v, %v", r, err)
	}
}

func TestIdempotencyKeysAreKeptTwentyFourHours(t *testing.T) {
	svc, _, clock, _ := newEnv(t, queue.Policy{})
	ctx := person("alice")
	in := contract.RunCreateIn{Agent: agent, Prompt: "p", IdempotencyKey: "k"}
	first, err := svc.RunCreate(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(23 * time.Hour)
	if _, err := svc.Purge(ctx, store.Retention{IdempotencyKeys: 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	if again, _ := svc.RunCreate(ctx, in); again.ID != first.ID {
		t.Fatal("the key was gone after 23 hours")
	}
	clock.Advance(2 * time.Hour)
	if _, err := svc.Purge(ctx, store.Retention{IdempotencyKeys: 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	if again, _ := svc.RunCreate(ctx, in); again.ID == first.ID {
		t.Fatal("the key was still kept after 25 hours")
	}
}

func TestRunListFiltersAndPages(t *testing.T) {
	svc, q, _, _ := newEnv(t, queue.Policy{})
	ctx := person("alice")
	for i := range 5 {
		a := agent
		if i%2 == 1 {
			a = contract.AgentRef{Namespace: "kagent", Name: "reviewer"}
		}
		if _, err := svc.RunCreate(ctx, contract.RunCreateIn{Agent: a, Prompt: "p"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := q.Cancel(ctx, store.ActorFrom(ctx), 1); err != nil {
		t.Fatal(err)
	}
	reviewer, err := svc.RunList(ctx, contract.RunListIn{Agent: "kagent/reviewer"})
	if err != nil || len(reviewer.Items) != 2 {
		t.Fatalf("by agent: %+v, %v", reviewer, err)
	}
	cancelled, err := svc.RunList(ctx, contract.RunListIn{State: contract.RunCancelled})
	if err != nil || len(cancelled.Items) != 1 || cancelled.Items[0].ID != "1" {
		t.Fatalf("by state: %+v, %v", cancelled, err)
	}
	var seen []string
	cursor := ""
	for {
		page, err := svc.RunList(ctx, contract.RunListIn{Page: ops.Page{Limit: 2, Cursor: cursor}})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Items {
			seen = append(seen, r.ID)
		}
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if strings.Join(seen, ",") != "5,4,3,2,1" {
		t.Fatalf("pages = %v", seen)
	}
	if _, err := svc.RunList(ctx, contract.RunListIn{Page: ops.Page{Cursor: "!!"}}); code(err) != ops.CodeInvalid {
		t.Fatalf("bad cursor: %v", err)
	}
}

func TestRunGetShowsAttemptsDeliveriesAndQuota(t *testing.T) {
	svc, q, _, exec := newEnv(t, queue.Policy{Quotas: map[string]queue.Quota{"kagent/implementor": {Max: 2, Window: time.Hour}}})
	ctx := person("alice")
	exec(`INSERT INTO deliveries (provider, delivery_id, webhook, event, outcome, retain_until) VALUES ('github', 'd-1', 'github-main', 'pull_request', 'accepted', now() + interval '1 day')`)
	res, err := q.Enqueue(ctx, store.ActorFrom(ctx), queue.EnqueueInput{Agent: "kagent/implementor", Source: "webhook", SourceRef: "github-main", GroupKey: "github/1/2",
		Prompt: "review", Hold: &queue.HoldPolicy{}, Event: &queue.EventRef{Kind: "pull_request", Ref: "d-1", DeliveryID: ptr(int64(1))}})
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO run_attempts (run_id, number, kind, message_id, state, session_id, turn_id, created_at, started_at) VALUES ($1, 1, 'start', 'run/1/1', 'started', 'sess-1', 'turn-1', now(), now())`, res.Run.ID)
	exec(`INSERT INTO quotas (run_id, agent, group_key, started_at) VALUES ($1, 'kagent/implementor', 'github/1/2', now())`, res.Run.ID)
	d, err := svc.RunGet(ctx, contract.RunIDIn{ID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Attempts) != 1 || d.Attempts[0].SessionID != "sess-1" || d.Attempts[0].Kind != contract.AttemptStart {
		t.Fatalf("attempts = %+v", d.Attempts)
	}
	if len(d.Deliveries) != 1 || d.Deliveries[0].Webhook != "github-main" || d.Deliveries[0].Outcome != contract.DeliveryAccepted || d.Deliveries[0].RunID != "1" {
		t.Fatalf("deliveries = %+v", d.Deliveries)
	}
	if len(d.Quota) != 1 || d.Quota[0].Used != 1 || d.Quota[0].Limit != 2 || d.Quota[0].Exhausted {
		t.Fatalf("quota = %+v", d.Quota)
	}
	if _, err := svc.RunGet(ctx, contract.RunIDIn{ID: "99"}); code(err) != ops.CodeNotFound {
		t.Fatalf("missing: %v", err)
	}
	if _, err := svc.RunGet(ctx, contract.RunIDIn{ID: "x"}); code(err) != ops.CodeNotFound {
		t.Fatalf("bad id: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestCancelRetryMove(t *testing.T) {
	svc, _, _, _ := newEnv(t, queue.Policy{})
	ctx := person("alice")
	r, err := svc.RunCreate(ctx, contract.RunCreateIn{Agent: agent, Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	moved, err := svc.RunMove(ctx, contract.RunMoveIn{ID: r.ID, Priority: 7})
	if err != nil || moved.Priority != 7 {
		t.Fatalf("move: %+v, %v", moved, err)
	}
	c, err := svc.RunCancel(ctx, contract.RunCancelIn{ID: r.ID})
	if err != nil || c.State != contract.RunCancelled || c.Outcome == nil || c.Outcome.Code != "cancelled" {
		t.Fatalf("cancel: %+v, %v", c, err)
	}
	if _, err := svc.RunCancel(ctx, contract.RunCancelIn{ID: r.ID}); code(err) != ops.CodeConflict {
		t.Fatalf("second cancel: %v", err)
	}
	if _, err := svc.RunMove(ctx, contract.RunMoveIn{ID: r.ID, Priority: 1}); code(err) != ops.CodeConflict {
		t.Fatalf("move of a cancelled run: %v", err)
	}
	again, err := svc.RunRetry(ctx, contract.RunCancelIn{ID: r.ID})
	if err != nil || again.ID == r.ID || again.State != contract.RunQueued || again.ParentRunID != r.ID {
		t.Fatalf("retry: %+v, %v", again, err)
	}
	if _, err := svc.RunRetry(ctx, contract.RunCancelIn{ID: again.ID}); code(err) != ops.CodeConflict {
		t.Fatalf("retry of a queued run: %v", err)
	}
}

func TestQueueGetPauseResumeAndWaitReasons(t *testing.T) {
	svc, _, _, exec := newEnv(t, queue.Policy{})
	ctx := person("alice")
	for range 2 {
		if _, err := svc.RunCreate(ctx, contract.RunCreateIn{Agent: agent, Prompt: "p"}); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE runs SET wait_reason = '{"code":"no_slot","message":"No free slot in pool \"default\"","since":"2026-12-16T10:00:00Z"}' WHERE id = 2`)
	st, err := svc.QueueGet(ctx, contract.QueueGetIn{})
	if err != nil {
		t.Fatal(err)
	}
	if st.Paused || st.Counts["queued"] != 2 || len(st.Waiting) != 2 || st.Waiting[0].Position != 1 {
		t.Fatalf("state = %+v", st)
	}
	var reason *contract.WaitReason
	for _, w := range st.Waiting {
		if w.RunID == "2" {
			reason = w.WaitReason
		}
	}
	if reason == nil || reason.Code != contract.WaitNoSlot || !strings.Contains(reason.Message, "No free slot") {
		t.Fatalf("reason = %+v", reason)
	}
	st, err = svc.QueuePause(ctx, contract.QueuePauseIn{Reason: "maintenance"})
	if err != nil || !st.Paused || st.PauseReason != "maintenance" {
		t.Fatalf("pause: %+v, %v", st, err)
	}
	ag := agent
	st, err = svc.QueuePause(ctx, contract.QueuePauseIn{Agent: &ag, Reason: "broken"})
	if err != nil || len(st.PausedAgents) != 1 || st.PausedAgents[0] != agent {
		t.Fatalf("pause agent: %+v, %v", st, err)
	}
	st, err = svc.QueueResume(ctx, contract.QueueResumeIn{})
	if err != nil || st.Paused || len(st.PausedAgents) != 1 {
		t.Fatalf("resume: %+v, %v", st, err)
	}
	st, err = svc.QueueResume(ctx, contract.QueueResumeIn{Agent: &ag})
	if err != nil || len(st.PausedAgents) != 0 {
		t.Fatalf("resume agent: %+v, %v", st, err)
	}
}

func TestQueueGetAndRunGetCarryTheContinuedSession(t *testing.T) {
	svc, q, _, _ := newEnv(t, queue.Policy{})
	ctx := person("alice")
	res, err := q.Enqueue(ctx, store.ActorFrom(ctx), queue.EnqueueInput{Agent: "kagent/implementor", Source: "session", GroupKey: "session:s-1", Prompt: "p",
		ContinueSessionID: "s-1", Hold: &queue.HoldPolicy{}})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := svc.RunCreate(ctx, contract.RunCreateIn{Agent: agent, Prompt: "p"})
	if err != nil || plain.ContinueSessionID != "" {
		t.Fatalf("plain run: %+v, %v", plain, err)
	}
	st, err := svc.QueueGet(ctx, contract.QueueGetIn{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, w := range st.Waiting {
		got[w.RunID] = w.ContinueSessionID
	}
	id := strconv.FormatInt(res.Run.ID, 10)
	if got[id] != "s-1" || got[plain.ID] != "" {
		t.Fatalf("waiting continue sessions = %v", got)
	}
	d, err := svc.RunGet(ctx, contract.RunIDIn{ID: id})
	if err != nil || d.Run.ContinueSessionID != "s-1" {
		t.Fatalf("run get: %+v, %v", d.Run, err)
	}
}

func TestQuotaListAndReset(t *testing.T) {
	svc, q, _, exec := newEnv(t, queue.Policy{Quotas: map[string]queue.Quota{"kagent/implementor": {Max: 1, Window: 24 * time.Hour}}})
	ctx := person("alice")
	res, err := q.Enqueue(ctx, store.ActorFrom(ctx), queue.EnqueueInput{Agent: "kagent/implementor", Source: "webhook", GroupKey: "github/1/2", Prompt: "p", Hold: &queue.HoldPolicy{}})
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO quotas (run_id, agent, group_key, started_at) VALUES ($1, 'kagent/implementor', 'github/1/2', now())`, res.Run.ID)
	list, err := svc.QuotaList(ctx, contract.QuotaListIn{})
	if err != nil || len(list.Items) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	qt := list.Items[0]
	if qt.Used != 1 || qt.Limit != 1 || !qt.Exhausted || qt.Agent == nil || *qt.Agent != agent || qt.Window != "24h" {
		t.Fatalf("quota = %+v", qt)
	}
	reset, err := svc.QuotaReset(ctx, contract.QuotaResetIn{Key: qt.Key})
	if err != nil || reset.Used != 0 || reset.Exhausted {
		t.Fatalf("reset = %+v, %v", reset, err)
	}
	if list, _ = svc.QuotaList(ctx, contract.QuotaListIn{}); len(list.Items) != 0 {
		t.Fatalf("after reset = %+v", list)
	}
	if _, err := svc.QuotaReset(ctx, contract.QuotaResetIn{Key: "###"}); code(err) != ops.CodeInvalid {
		t.Fatalf("bad key: %v", err)
	}
	if _, err := svc.QuotaReset(ctx, contract.QuotaResetIn{Key: runs.QuotaKey("kagent/unknown", "g")}); code(err) != ops.CodeNotFound {
		t.Fatalf("unknown quota: %v", err)
	}
}

func TestRewriteTurnsStoredEventsIntoContractPayloads(t *testing.T) {
	svc, q, _, _ := newEnv(t, queue.Policy{})
	ctx := person("alice")
	if _, err := svc.RunCreate(ctx, contract.RunCreateIn{Agent: agent, Prompt: "p"}); err != nil {
		t.Fatal(err)
	}
	if err := q.Pause(ctx, store.ActorFrom(ctx), "", "x"); err != nil {
		t.Fatal(err)
	}
	evs, err := store.ListEvents(ctx, svc.DB(), 0, 10)
	if err != nil || len(evs) != 2 {
		t.Fatalf("events = %+v, %v", evs, err)
	}
	raw, err := svc.Rewrite(ctx, evs[0])
	if err != nil {
		t.Fatal(err)
	}
	var run contract.Run
	if err := json.Unmarshal(raw, &run); err != nil || run.ID != "1" || run.Agent != agent || run.State != contract.RunQueued {
		t.Fatalf("run payload = %s, %v", raw, err)
	}
	raw, err = svc.Rewrite(ctx, evs[1])
	if err != nil {
		t.Fatal(err)
	}
	var st contract.QueueState
	if err := json.Unmarshal(raw, &st); err != nil || !st.Paused {
		t.Fatalf("queue payload = %s, %v", raw, err)
	}
}

func TestSecretsInAgentTextNeverShowInARun(t *testing.T) {
	svc, q, _, exec := newEnv(t, queue.Policy{})
	ctx := person("alice")
	canary := "ghp_" + strings.Repeat("A1b2", 6)
	r, err := svc.RunCreate(ctx, contract.RunCreateIn{Agent: agent, Prompt: "token " + canary})
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE runs SET state = 'failed', finished_at = now(), outcome = $2 WHERE id = $1`, 1, `{"code":"gave_up","message":"crash with `+canary+`"}`)
	_ = q
	got, err := svc.RunGet(ctx, contract.RunIDIn{ID: r.ID})
	b, _ := json.Marshal(got)
	if err != nil || strings.Contains(string(b), canary) {
		t.Fatalf("canary shown: %s", b)
	}
}

func TestRewriteTellsABrokenPayloadFromAStateThatCannotBeReadNow(t *testing.T) {
	svc, _, _, _ := newEnv(t, queue.Policy{})
	if _, err := svc.Rewrite(t.Context(), store.Event{ID: 1, Type: "run.updated", Data: []byte(`[]`)}); err == nil || events.IsTransient(err) {
		t.Fatalf("a broken payload = %v, want an error about the event", err)
	}
	svc.DB().Close()
	if _, err := svc.Rewrite(t.Context(), store.Event{ID: 2, Type: "queue.updated", Data: []byte(`{}`)}); !events.IsTransient(err) {
		t.Fatalf("without the database = %v, want a transient error", err)
	}
}

func TestAnAgentStartsOnlyAgentsOfItsProjectAndReadsOnlyItsRuns(t *testing.T) {
	pool := storetest.New(t)
	clock := &store.Clock{}
	q, err := queue.New(pool, clock, queue.Policy{}, transcript.Mask)
	if err != nil {
		t.Fatal(err)
	}
	projectOf := func(a string) string {
		if a == "kagent/reviewer" {
			return "b"
		}
		return "a"
	}
	q.SetProjectOf(projectOf)
	svc := runs.New(runs.Options{Queue: q, Pool: pool, Clock: clock, Mask: transcript.Mask, ProjectOf: projectOf, StartsDepth: 3,
		Agents: map[string]bool{"kagent/implementor": true, "kagent/reviewer": true}, Starts: map[string][]string{"kagent/implementor": {"*"}},
		Reads: map[string][]string{"kagent/implementor": {"*"}}})
	if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
		VALUES ('s1', 's1', 'kagent/implementor', 'idle', 's1', '{}', now(), now(), 'console', 'a')`); err != nil {
		t.Fatal(err)
	}
	other, err := svc.RunCreate(person("alice"), contract.RunCreateIn{Agent: contract.AgentRef{Namespace: "kagent", Name: "reviewer"}, Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	caller := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:s1", Name: "kagent/implementor"})
	if _, err := svc.RunCreate(caller, contract.RunCreateIn{Agent: contract.AgentRef{Namespace: "kagent", Name: "reviewer"}, Prompt: "y"}); code(err) != ops.CodeForbidden {
		t.Fatalf("start across projects: %v", err)
	}
	if _, err := svc.RunCreate(caller, contract.RunCreateIn{Agent: agent, Prompt: "z"}); err != nil {
		t.Fatalf("start inside the project: %v", err)
	}
	if _, err := svc.RunGet(caller, contract.RunIDIn{ID: other.ID}); code(err) != ops.CodeNotFound {
		t.Fatalf("run of another project: %v", err)
	}
	list, err := svc.RunList(caller, contract.RunListIn{ProjectID: "b"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range list.Items {
		if r.ProjectID != "a" {
			t.Fatalf("run of project %s listed for an agent of a", r.ProjectID)
		}
	}
}

func globalEnv(t *testing.T, tweak ...func(*runs.Options)) (*runs.Service, *pgxpool.Pool) {
	t.Helper()
	pool := storetest.New(t)
	clock := &store.Clock{}
	q, err := queue.New(pool, clock, queue.Policy{}, transcript.Mask)
	if err != nil {
		t.Fatal(err)
	}
	of := projects.New(projects.Options{
		Titles: map[string]string{"a": "A", "b": "B", "c": "C"}, Agents: map[string]string{"kagent/worker": "a", "kagent/other": "b"},
		Global: map[string]config.GlobalAgent{"kagent/dreamer": {Grants: map[string]string{"a": "write", "b": "read", "*": "read"}}},
	})
	q.SetProjectOf(of.ProjectOf)
	q.SetDeclared(func(id string) bool { return id == "a" || id == "b" || id == "c" })
	o := runs.Options{Queue: q, Pool: pool, Clock: clock, Mask: transcript.Mask, ProjectOf: of.ProjectOf, CanWrite: of.CanWrite, CanBindGlobal: of.CanBindGlobal, StartsDepth: 3,
		Agents: map[string]bool{"kagent/dreamer": true, "kagent/worker": true, "kagent/other": true}, Starts: map[string][]string{"kagent/dreamer": {"*"}}}
	for _, f := range tweak {
		f(&o)
	}
	svc := runs.New(o)
	return svc, pool
}

func TestAGlobalAgentRunIsBoundToAProjectItHoldsAWriteGrantOn(t *testing.T) {
	svc, pool := globalEnv(t)
	dreamer := contract.AgentRef{Namespace: "kagent", Name: "dreamer"}
	for name, project := range map[string]string{"no project": "", "read grant": "b", "wildcard read": "c"} {
		if _, err := svc.RunCreate(person("alice"), contract.RunCreateIn{Agent: dreamer, Prompt: "x", ProjectID: project}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	r, err := svc.RunCreate(person("alice"), contract.RunCreateIn{Agent: dreamer, Prompt: "x", ProjectID: "a"})
	if err != nil || r.ProjectID != "a" {
		t.Fatalf("run = %+v, %v", r, err)
	}
	g, err := svc.RunCreate(person("alice"), contract.RunCreateIn{Agent: dreamer, Prompt: "x", ProjectID: "global"})
	if err != nil || g.ProjectID != "global" {
		t.Fatalf("run bound to global = %+v, %v", g, err)
	}
	if _, err := svc.RunCreate(person("alice"), contract.RunCreateIn{Agent: contract.AgentRef{Namespace: "kagent", Name: "worker"}, Prompt: "x", ProjectID: "global"}); err == nil {
		t.Fatal("an agent of project a was bound to global")
	}
	if _, err := svc.RunCreate(person("alice"), contract.RunCreateIn{Agent: contract.AgentRef{Namespace: "kagent", Name: "worker"}, Prompt: "x", ProjectID: "b"}); err == nil {
		t.Fatal("an agent of project a was bound to b")
	}

	for id, project := range map[string]string{"s-a": "a", "s-b": "b", "s-g": "global"} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
			VALUES ($1, $1, 'kagent/dreamer', 'idle', $1, '{}', now(), now(), 'console', $2)`, id, project); err != nil {
			t.Fatal(err)
		}
	}
	caller := func(session string) context.Context {
		return ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:" + session, Name: "kagent/dreamer"})
	}
	if _, err := svc.RunCreate(caller("s-a"), contract.RunCreateIn{Agent: contract.AgentRef{Namespace: "kagent", Name: "worker"}, Prompt: "y"}); err != nil {
		t.Fatalf("a session bound to a starts an agent of a: %v", err)
	}
	for _, session := range []string{"s-b", "missing"} {
		if _, err := svc.RunCreate(caller(session), contract.RunCreateIn{Agent: contract.AgentRef{Namespace: "kagent", Name: "worker"}, Prompt: "y"}); code(err) != ops.CodeForbidden {
			t.Errorf("session %s started an agent of project a: %v", session, err)
		}
	}
	if _, err := svc.RunCreate(caller("s-b"), contract.RunCreateIn{Agent: dreamer, Prompt: "y", ProjectID: "a"}); code(err) != ops.CodeForbidden {
		t.Fatalf("a session bound to b bound a run to a: %v", err)
	}
}

func TestACrossReadingSessionReadsEveryRunInFullAndStartsNothing(t *testing.T) {
	svc, pool := globalEnv(t, func(o *runs.Options) { o.CrossRead = func(agent string) bool { return agent == "kagent/dreamer" } })
	if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
		VALUES ('s-g', 's-g', 'kagent/dreamer', 'idle', 's-g', '{}', now(), now(), 'console', 'global')`); err != nil {
		t.Fatal(err)
	}
	caller := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:s-g", Name: "kagent/dreamer"})
	worker := contract.AgentRef{Namespace: "kagent", Name: "worker"}
	made, err := svc.RunCreate(person("alice"), contract.RunCreateIn{Agent: worker, Prompt: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.RunGet(caller, contract.RunIDIn{ID: made.ID})
	if err != nil || got.Run.Prompt != "secret" {
		t.Fatalf("run_get = %+v, %v", got.Run, err)
	}
	list, err := svc.RunList(caller, contract.RunListIn{ProjectID: "a"})
	if err != nil || len(list.Items) != 1 || list.Items[0].ID != made.ID {
		t.Fatalf("run_list of a = %+v, %v", list.Items, err)
	}
	if _, err := svc.RunCreate(caller, contract.RunCreateIn{Agent: worker, Prompt: "y"}); code(err) != ops.CodeForbidden {
		t.Fatalf("a cross reader started a run: %v", err)
	}
}

func TestRunFanoutStartsTheCallersOwnAgentInOneProject(t *testing.T) {
	svc, pool := globalEnv(t, func(o *runs.Options) {
		o.Fanout = []string{"kagent/dreamer"}
		o.CrossRead = func(agent string) bool { return agent == "kagent/dreamer" }
	})
	for id, project := range map[string]string{"s-g": "global", "s-a": "a"} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
			VALUES ($1, $1, 'kagent/dreamer', 'idle', $1, '{}', now(), now(), 'console', $2)`, id, project); err != nil {
			t.Fatal(err)
		}
	}
	as := func(session string) context.Context {
		return ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:" + session, Name: "kagent/dreamer"})
	}
	since := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

	r, err := svc.RunFanout(as("s-g"), contract.RunFanoutIn{ProjectID: "a", Since: since})
	if err != nil {
		t.Fatal(err)
	}
	if r.Agent != (contract.AgentRef{Namespace: "kagent", Name: "dreamer"}) || r.ProjectID != "a" || r.ParentSessionID != "s-g" ||
		r.Prompt != "Dream run for project a, sessions since 2026-12-20T00:00:00Z. Follow your ROLE prompt." {
		t.Fatalf("run = %+v", r)
	}

	noFanout, _ := globalEnv(t)
	for name, c := range map[string]struct {
		svc *runs.Service
		ctx context.Context
		in  contract.RunFanoutIn
	}{
		"read grant":         {svc, as("s-g"), contract.RunFanoutIn{ProjectID: "b", Since: since}},
		"global":             {svc, as("s-g"), contract.RunFanoutIn{ProjectID: "global", Since: since}},
		"child of a project": {svc, as("s-a"), contract.RunFanoutIn{ProjectID: "a", Since: since}},
		"person":             {svc, person("alice"), contract.RunFanoutIn{ProjectID: "a", Since: since}},
		"not listed":         {noFanout, as("s-g"), contract.RunFanoutIn{ProjectID: "a", Since: since}},
	} {
		if _, err := c.svc.RunFanout(c.ctx, c.in); code(err) != ops.CodeForbidden {
			t.Errorf("%s: err = %v, want forbidden", name, err)
		}
	}
}

func TestAGlobalBoundSessionStartsOnlyInWriteGrantedProjectsAndReadsOnlyRunStatus(t *testing.T) {
	svc, pool := globalEnv(t)
	for id, project := range map[string]string{"s-g": "global", "s-r": "global"} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
			VALUES ($1, $1, 'kagent/dreamer', 'idle', $1, '{}', now(), now(), 'console', $2)`, id, project); err != nil {
			t.Fatal(err)
		}
	}
	caller := func(session string) context.Context {
		return ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:" + session, Name: "kagent/dreamer"})
	}
	dreamer := contract.AgentRef{Namespace: "kagent", Name: "dreamer"}
	worker := contract.AgentRef{Namespace: "kagent", Name: "worker"}
	other := contract.AgentRef{Namespace: "kagent", Name: "other"}

	started, err := svc.RunCreate(caller("s-g"), contract.RunCreateIn{Agent: dreamer, Prompt: "y", ProjectID: "a"})
	if err != nil || started.ProjectID != "a" {
		t.Fatalf("run in a write-granted project = %+v, %v", started, err)
	}
	if _, err := svc.RunCreate(caller("s-g"), contract.RunCreateIn{Agent: worker, Prompt: "y"}); err != nil {
		t.Fatalf("an agent of a write-granted project: %v", err)
	}
	if _, err := svc.RunCreate(caller("s-g"), contract.RunCreateIn{Agent: other, Prompt: "y"}); code(err) != ops.CodeForbidden {
		t.Fatalf("an agent of a read-granted project: %v", err)
	}
	if _, err := svc.RunCreate(caller("s-g"), contract.RunCreateIn{Agent: dreamer, Prompt: "y", ProjectID: "b"}); err == nil {
		t.Fatal("a run in a read-granted project was started")
	}
	if got, err := svc.RunGet(caller("s-g"), contract.RunIDIn{ID: started.ID}); err != nil || got.Run.ID != started.ID {
		t.Fatalf("run_get of a run it started = %+v, %v", got, err)
	}
	if got, _ := svc.RunGet(caller("s-g"), contract.RunIDIn{ID: started.ID}); got.Run.Prompt != "" {
		t.Fatalf("run_get of a run in another project showed its prompt: %q", got.Run.Prompt)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, parent_session_id, root_session_id, creator, created_at, last_activity_at, origin, project_id)
		VALUES ('s-child', 's-child', 'kagent/dreamer', 'idle', 's-g', 's-g', '{}', now(), now(), 'console', 'a')`); err != nil {
		t.Fatal(err)
	}
	grandchild, err := svc.RunCreate(caller("s-child"), contract.RunCreateIn{Agent: worker, Prompt: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunGet(caller("s-g"), contract.RunIDIn{ID: grandchild.ID}); code(err) != ops.CodeNotFound {
		t.Fatalf("run_get of a run a project-bound child started: %v", err)
	}
	if _, err := svc.RunGet(caller("s-r"), contract.RunIDIn{ID: started.ID}); code(err) != ops.CodeNotFound {
		t.Fatalf("run_get of a run another session started: %v", err)
	}
}
