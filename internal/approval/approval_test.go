package approval_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

// recorder is a Decider that remembers what it was asked.
type recorder struct {
	mu      sync.Mutex
	in      []contract.ApprovalDecideIn
	decided []contract.Approval
	err     error
}

func (r *recorder) Decide(_ context.Context, _ pgx.Tx, _ contract.Approval, in contract.ApprovalDecideIn) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.in = append(r.in, in)
	return r.err
}

func (r *recorder) Decided(a contract.Approval) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.decided = append(r.decided, a)
}

func as(t *testing.T, kind ops.ActorKind) context.Context {
	t.Helper()
	return ops.WithActor(t.Context(), ops.Actor{Subject: "u1", Name: "Ada", Kind: kind, Via: ops.ViaWeb, Roles: []ops.Role{ops.RoleAdmin}})
}

func create(t *testing.T, pool *pgxpool.Pool, n approval.Request) contract.Approval {
	t.Helper()
	var a contract.Approval
	err := store.InTx(t.Context(), pool, func(tx pgx.Tx) (err error) {
		a, err = approval.Create(t.Context(), tx, nil, store.System, n)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func code(err error) ops.Code {
	var e *ops.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func eventTypes(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	evs, err := store.ListEvents(t.Context(), pool, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range evs {
		out = append(out, e.Type)
	}
	return strings.Join(out, " ")
}

func TestDecide_PersonApproves(t *testing.T) {
	pool, rec := storetest.New(t), &recorder{}
	svc := approval.New(approval.Options{Pool: pool, Deciders: map[contract.ApprovalKind]approval.Decider{contract.ApprovalTool: rec}})
	a := create(t, pool, approval.Request{Kind: contract.ApprovalTool, SessionID: "s1", Title: "run it",
		Tools: []contract.ToolRequest{{Name: "bash", Input: map[string]any{"command": "ls"}}}})
	if a.State != contract.ApprovalPending || a.Tools[0].Name != "bash" {
		t.Fatalf("created %+v", a)
	}
	got, err := svc.ApprovalDecide(as(t, ops.ActorPerson), contract.ApprovalDecideIn{ID: a.ID, Decision: contract.DecisionApprove, Comment: "fine"})
	if err != nil {
		t.Fatal(err)
	}
	if got.State != contract.ApprovalApproved || got.DecidedBy == nil || got.DecidedBy.Subject != "u1" || got.DecidedAt == nil || got.Comment != "fine" {
		t.Fatalf("decided %+v", got)
	}
	if len(rec.in) != 1 || len(rec.decided) != 1 || rec.decided[0].State != contract.ApprovalApproved {
		t.Fatalf("decider saw %+v, %+v", rec.in, rec.decided)
	}
	if ev := eventTypes(t, pool); ev != "approval.created approval.decided" {
		t.Fatalf("events: %s", ev)
	}
	read, err := svc.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: a.ID})
	if err != nil || read.DecidedBy == nil || read.DecidedBy.Name != "Ada" || read.Tools[0].Input["command"] != "ls" {
		t.Fatalf("read back %+v, %v", read, err)
	}
	if _, err := svc.ApprovalDecide(as(t, ops.ActorPerson), contract.ApprovalDecideIn{ID: a.ID, Decision: contract.DecisionReject}); code(err) != ops.CodeConflict {
		t.Fatalf("second decision: %v", err)
	}
}

// Only a person, or a helper that works for one, decides: an agent never does, whatever roles it carries.
func TestDecide_OnlyPeopleAndTheirHelpers(t *testing.T) {
	pool, rec := storetest.New(t), &recorder{}
	svc := approval.New(approval.Options{Pool: pool, Deciders: map[contract.ApprovalKind]approval.Decider{contract.ApprovalTool: rec}})
	a := create(t, pool, approval.Request{Kind: contract.ApprovalTool, SessionID: "s1"})
	in := contract.ApprovalDecideIn{ID: a.ID, Decision: contract.DecisionApprove}
	for _, kind := range []ops.ActorKind{ops.ActorAgent, ops.ActorSystem, "", "robot"} {
		if _, err := svc.ApprovalDecide(as(t, kind), in); code(err) != ops.CodeForbidden {
			t.Errorf("actor kind %q: %v, want forbidden", kind, err)
		}
	}
	if _, err := svc.ApprovalDecide(t.Context(), in); code(err) != ops.CodeUnauthenticated {
		t.Errorf("no actor: %v", err)
	}
	if len(rec.in) != 0 {
		t.Fatalf("the decider was called: %+v", rec.in)
	}
	if _, err := svc.ApprovalDecide(as(t, ops.ActorHelper), in); err != nil {
		t.Fatalf("a helper: %v", err)
	}
}

type service struct {
	unimplemented
	contract.Approvals
}

// unimplemented puts the other areas one level deeper, so that Approvals wins.
type unimplemented struct{ contract.Unimplemented }

// The registry refuses the agent too, before the service is asked.
func TestDecide_RegistryRefusesAgents(t *testing.T) {
	pool, rec := storetest.New(t), &recorder{}
	svc := approval.New(approval.Options{Pool: pool, Deciders: map[contract.ApprovalKind]approval.Decider{contract.ApprovalTool: rec}})
	a := create(t, pool, approval.Request{Kind: contract.ApprovalTool, SessionID: "s1"})
	reg := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	if err := contract.Register(reg, service{Approvals: svc}); err != nil {
		t.Fatal(err)
	}
	op, _ := reg.Lookup("approval_decide")
	raw := []byte(`{"id":"` + a.ID + `","decision":"approve"}`)
	if _, err := op.Invoke(as(t, ops.ActorAgent), raw); code(err) != ops.CodeForbidden {
		t.Fatalf("agent through the registry: %v", err)
	}
	if _, err := op.Invoke(as(t, ops.ActorPerson), raw); err != nil {
		t.Fatalf("person through the registry: %v", err)
	}
}

func TestDecide_RefusalOfTheDeciderWritesNothing(t *testing.T) {
	pool, rec := storetest.New(t), &recorder{err: ops.Conflict("the head moved", nil)}
	svc := approval.New(approval.Options{Pool: pool, Deciders: map[contract.ApprovalKind]approval.Decider{contract.ApprovalTool: rec}})
	a := create(t, pool, approval.Request{Kind: contract.ApprovalTool, SessionID: "s1"})
	ctx := as(t, ops.ActorPerson)
	if _, err := svc.ApprovalDecide(ctx, contract.ApprovalDecideIn{ID: a.ID, Decision: contract.DecisionApprove}); code(err) != ops.CodeConflict {
		t.Fatalf("refusal: %v", err)
	}
	got, err := svc.ApprovalGet(ctx, contract.ApprovalIDIn{ID: a.ID})
	if err != nil || got.State != contract.ApprovalPending || len(rec.decided) != 0 {
		t.Fatalf("after a refusal %+v, %v, decided %v", got, err, rec.decided)
	}
	for _, in := range []contract.ApprovalDecideIn{{ID: a.ID, Decision: "maybe"}, {ID: a.ID, Decision: contract.DecisionReject, Comment: strings.Repeat("x", 20000)},
		{ID: a.ID, Decision: contract.DecisionReject, Comment: "a\x00b"}} {
		if _, err := svc.ApprovalDecide(ctx, in); code(err) != ops.CodeInvalid {
			t.Errorf("%.20v: %v, want invalid", in.Decision, err)
		}
	}
	for _, id := range []string{"999", "x", "", "-1"} {
		if _, err := svc.ApprovalDecide(ctx, contract.ApprovalDecideIn{ID: id, Decision: contract.DecisionApprove}); code(err) != ops.CodeNotFound {
			t.Errorf("id %q: %v, want not found", id, err)
		}
	}
	q := create(t, pool, approval.Request{Kind: contract.ApprovalQuestion, SessionID: "s1"})
	if _, err := svc.ApprovalDecide(ctx, contract.ApprovalDecideIn{ID: q.ID, Decision: contract.DecisionApprove}); code(err) != ops.CodeUnavailable {
		t.Errorf("kind without a decider: %v, want unavailable", err)
	}
}

func TestDecide_TwoAtTheSameTimeOneWins(t *testing.T) {
	pool, rec := storetest.New(t), &recorder{}
	svc := approval.New(approval.Options{Pool: pool, Deciders: map[contract.ApprovalKind]approval.Decider{contract.ApprovalTool: rec}})
	a := create(t, pool, approval.Request{Kind: contract.ApprovalTool, SessionID: "s1"})
	ctx := as(t, ops.ActorPerson)
	errs := make(chan error, 8)
	for i := range 8 {
		d := contract.DecisionApprove
		if i%2 == 1 {
			d = contract.DecisionReject
		}
		go func() {
			_, err := svc.ApprovalDecide(ctx, contract.ApprovalDecideIn{ID: a.ID, Decision: d})
			errs <- err
		}()
	}
	won := 0
	for range 8 {
		switch err := <-errs; {
		case err == nil:
			won++
		case code(err) != ops.CodeConflict:
			t.Errorf("loser got %v", err)
		}
	}
	if won != 1 || len(rec.decided) != 1 {
		t.Fatalf("%d decisions won, %d carried out", won, len(rec.decided))
	}
}

func TestList_FiltersAndPages(t *testing.T) {
	pool := storetest.New(t)
	svc := approval.New(approval.Options{Pool: pool})
	for _, s := range []string{"s1", "s2", "s1"} {
		create(t, pool, approval.Request{Kind: contract.ApprovalTool, SessionID: s, Title: "in " + s})
	}
	last := create(t, pool, approval.Request{Kind: contract.ApprovalQuestion, SessionID: "s1", Questions: []contract.Question{{ID: "q", Text: "Which?"}}})
	if err := store.InTx(t.Context(), pool, func(tx pgx.Tx) error {
		return approval.Close(t.Context(), tx, nil, store.System, last.ID, contract.ApprovalExpired)
	}); err != nil {
		t.Fatal(err)
	}
	first, err := svc.ApprovalList(t.Context(), contract.ApprovalListIn{Page: ops.Page{Limit: 2}, SessionID: "s1"})
	if err != nil || len(first.Items) != 2 || first.Items[0].ID != last.ID || first.NextCursor == "" {
		t.Fatalf("first page %+v, %v", first, err)
	}
	second, err := svc.ApprovalList(t.Context(), contract.ApprovalListIn{Page: ops.Page{Limit: 2, Cursor: first.NextCursor}, SessionID: "s1"})
	if err != nil || len(second.Items) != 1 || second.NextCursor != "" {
		t.Fatalf("second page %+v, %v", second, err)
	}
	expired, err := svc.ApprovalList(t.Context(), contract.ApprovalListIn{State: contract.ApprovalExpired, Kind: contract.ApprovalQuestion})
	if err != nil || len(expired.Items) != 1 || expired.Items[0].Questions[0].Text != "Which?" {
		t.Fatalf("expired %+v, %v", expired, err)
	}
	if _, err := svc.ApprovalList(t.Context(), contract.ApprovalListIn{Page: ops.Page{Cursor: "x'"}}); code(err) != ops.CodeInvalid {
		t.Fatalf("bad cursor: %v", err)
	}
}

func TestCreate_MasksWhatTheAgentSent(t *testing.T) {
	pool := storetest.New(t)
	token := "ghp_" + strings.Repeat("a", 36)
	a := create(t, pool, approval.Request{Kind: contract.ApprovalTool, SessionID: "s1", Title: "use " + token,
		Tools: []contract.ToolRequest{{Name: "bash", Input: map[string]any{"args": []any{"x", map[string]any{"deep": token}}}}}})
	var dump string
	if err := pool.QueryRow(t.Context(), `SELECT (SELECT string_agg(a::text, '') FROM approvals a) || (SELECT string_agg(e::text, '') FROM events e)`).Scan(&dump); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(dump, token) || !strings.Contains(a.Title, "[REDACTED:github]") {
		t.Fatalf("token kept: title %q", a.Title)
	}
}
