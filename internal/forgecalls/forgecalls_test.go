package forgecalls_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/forgecalls"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

type fakeGate struct {
	mu     sync.Mutex
	sha    string
	down   bool
	reason string
	hidden int
	pool   *pgxpool.Pool
}

func (h *fakeGate) ForgeHeadGet(_ context.Context, in gitgate.HeadIn) (gitgate.Head, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.down {
		return gitgate.Head{}, ops.Unavailable("no answer")
	}
	return gitgate.Head{Found: true, SHA: h.sha, Title: "Fix the lease", Base: "main", Link: "https://forge.example.com/" + in.Repository}, nil
}

func (h *fakeGate) ForgeChange(ctx context.Context, in gitgate.ForgeChangeIn) (gitgate.ForgeChangeOut, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reason != "" {
		return gitgate.ForgeChangeOut{Reason: h.reason, Checks: "unknown"}, nil
	}
	var id int64
	err := h.pool.QueryRow(ctx, `INSERT INTO changes (repository, ref, head_sha, state, created_at, approval_id, forge, hidden)
		VALUES ('x/y', 'forge/' || $1::text, $2, 'pending', now(), $1::bigint, true, jsonb_build_object('count', $3::int, 'places', '[]'::jsonb)) RETURNING id`, in.ApprovalID, in.HeadSHA, h.hidden).Scan(&id)
	if err != nil {
		return gitgate.ForgeChangeOut{}, err
	}
	_, err = h.pool.Exec(ctx, "UPDATE approvals SET change_id = $2 WHERE id = $1::bigint", in.ApprovalID, id)
	return gitgate.ForgeChangeOut{ChangeID: "1", Checks: "passed"}, err
}

func (h *fakeGate) set(sha string) {
	h.mu.Lock()
	h.sha = sha
	h.mu.Unlock()
}

type world struct {
	heads     *fakeGate
	svc       *forgecalls.Service
	approvals *approval.Service
	pool      *pgxpool.Pool
}

func newWorld(t *testing.T) *world {
	t.Helper()
	pool := storetest.New(t)
	clock := &store.Clock{}
	h := &fakeGate{sha: "aaaa", pool: pool}
	svc, err := forgecalls.New(forgecalls.Options{Pool: pool, Clock: clock, Gate: h, Changes: gitgate.NewRecords(pool, clock), ServiceAccounts: []string{"proxy/mcp-login"}})
	if err != nil {
		t.Fatal(err)
	}
	return &world{heads: h, svc: svc, pool: pool, approvals: approval.New(approval.Options{Pool: pool, Clock: clock, Deciders: map[contract.ApprovalKind]approval.Decider{contract.ApprovalForge: svc}})}
}

func merge(number int, extra string) forgecalls.Request {
	return forgecalls.Request{Agent: "agents/dev", Server: "github", Tool: "merge_pull_request",
		Arguments: json.RawMessage(`{"owner":"example-owner","repo":"app-a","pullNumber":` + itoa(number) + extra + `}`)}
}

func open(title string) forgecalls.Request {
	return forgecalls.Request{Agent: "agents/dev", Server: "github", Tool: "create_pull_request",
		Arguments: json.RawMessage(`{"owner":"example-owner","repo":"app-a","title":"` + title + `","head":"agent/lease","base":"main","body":"text"}`)}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func person(t *testing.T) context.Context {
	return ops.WithActor(t.Context(), ops.Actor{Subject: "u1", Name: "Ada", Kind: ops.ActorPerson, Via: ops.ViaWeb, Roles: []ops.Role{ops.RoleAdmin}})
}

func (w *world) check(t *testing.T, r forgecalls.Request) forgecalls.Answer {
	t.Helper()
	a, err := w.svc.Check(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (w *world) decide(t *testing.T, id string, d contract.Decision, comment string) error {
	t.Helper()
	a, err := w.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	in := contract.ApprovalDecideIn{ID: id, Decision: d, Comment: comment}
	if a.ChangeID != "" {
		in.ExpectedHead = a.Forge.HeadSHA
	}
	_, err = w.approvals.ApprovalDecide(person(t), in)
	return err
}

func TestAHeldCallPassesOnceAfterApproval(t *testing.T) {
	w := newWorld(t)
	held := w.check(t, merge(7, ""))
	if held.Result != "held" || held.ID == "" || held.Text == "" {
		t.Fatalf("first call = %+v", held)
	}
	if again := w.check(t, merge(7, "")); again.Result != "held" || again.ID != held.ID {
		t.Fatalf("repeated call = %+v", again)
	}
	a, err := w.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: held.ID})
	if err != nil || a.Kind != contract.ApprovalForge || a.Forge == nil || a.Forge.HeadSHA != "aaaa" || a.Forge.Number != "7" || !a.Forge.Approvable {
		t.Fatalf("approval = %+v, %v", a, err)
	}
	if err := w.decide(t, held.ID, contract.DecisionApprove, ""); err != nil {
		t.Fatal(err)
	}
	if got := w.check(t, merge(7, "")); got.Result != "allow" {
		t.Fatalf("approved call = %+v", got)
	}
	if next := w.check(t, merge(7, "")); next.Result != "held" || next.ID == held.ID {
		t.Fatalf("next call = %+v", next)
	}
}

func TestTwoCallsAtOnceGiveOneAllow(t *testing.T) {
	w := newWorld(t)
	held := w.check(t, open("Fix"))
	if err := w.decide(t, held.ID, contract.DecisionApprove, ""); err != nil {
		t.Fatal(err)
	}
	results := make(chan string, 8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			a, err := w.svc.Check(t.Context(), open("Fix"))
			if err != nil {
				results <- err.Error()
				return
			}
			results <- a.Result
		})
	}
	wg.Wait()
	close(results)
	allowed := 0
	for r := range results {
		if r == "allow" {
			allowed++
		} else if r != "held" {
			t.Errorf("answer %q", r)
		}
	}
	if allowed != 1 {
		t.Fatalf("%d calls were allowed", allowed)
	}
}

func TestAMovedHeadVoidsTheApproval(t *testing.T) {
	w := newWorld(t)
	held := w.check(t, merge(7, ""))
	if err := w.decide(t, held.ID, contract.DecisionApprove, ""); err != nil {
		t.Fatal(err)
	}
	w.heads.set("bbbb")
	again := w.check(t, merge(7, ""))
	if again.Result != "held" || again.ID == held.ID {
		t.Fatalf("after the move = %+v", again)
	}
	old, _ := w.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: held.ID})
	fresh, _ := w.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: again.ID})
	if old.State != contract.ApprovalSuperseded || fresh.Forge.HeadSHA != "bbbb" {
		t.Fatalf("old %s, new head %s", old.State, fresh.Forge.HeadSHA)
	}
}

func TestAChangedCallReplacesThePendingOneAndARefusalAnswersWithItsReason(t *testing.T) {
	w := newWorld(t)
	first := w.check(t, open("Fix"))
	second := w.check(t, open("Fix it better"))
	if second.ID == first.ID {
		t.Fatal("a changed call kept the old approval")
	}
	if a, _ := w.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: first.ID}); a.State != contract.ApprovalSuperseded {
		t.Fatalf("old state %s", a.State)
	}
	if err := w.decide(t, second.ID, contract.DecisionReject, "not this week"); err != nil {
		t.Fatal(err)
	}
	if got := w.check(t, open("Fix it better")); got.Result != "refused" || !strings.Contains(got.Text, "not this week") {
		t.Fatalf("after the refusal = %+v", got)
	}
}

func TestAMergeWithoutAKnownHeadCannotBeApprovedAndOddArgumentsAreNeverAllowed(t *testing.T) {
	w := newWorld(t)
	w.heads.down = true
	held := w.check(t, merge(7, ""))
	if held.Result != "held" || !strings.Contains(held.Text, "not known") {
		t.Fatalf("answer = %+v", held)
	}
	err := w.decide(t, held.ID, contract.DecisionApprove, "")
	if e, ok := err.(*ops.Error); !ok || e.Code != ops.CodeConflict {
		t.Fatalf("approving it = %v", err)
	}
	for _, args := range []string{`{}`, `[]`, `{"owner":"o","repo":"r","pullNumber":"x"}`, `{"owner":"o","repo":"r","pullNumber":1,"commit_message":5}`, `not json`} {
		r := merge(1, "")
		r.Arguments = json.RawMessage(args)
		if got := w.check(t, r); got.Result == "allow" {
			t.Errorf("%s was allowed", args)
		}
	}
	other := forgecalls.Request{Agent: "agents/dev", Server: "github", Tool: "list_pull_requests", Arguments: json.RawMessage(`{}`)}
	if got := w.check(t, other); got.Result != "allow" {
		t.Fatalf("a tool that is not held = %+v", got)
	}
}

func TestAnAgentCannotDecide(t *testing.T) {
	w := newWorld(t)
	held := w.check(t, open("Fix"))
	ctx := ops.WithActor(t.Context(), ops.Actor{Subject: "agents/dev", Kind: ops.ActorAgent, Via: ops.ViaAPI, Roles: []ops.Role{ops.RoleAdmin}})
	if _, err := w.approvals.ApprovalDecide(ctx, contract.ApprovalDecideIn{ID: held.ID, Decision: contract.DecisionApprove}); err == nil {
		t.Fatal("an agent decided")
	}
	if got := w.check(t, open("Fix")); got.Result != "held" {
		t.Fatalf("answer = %+v", got)
	}
}

type reviewer map[string]string

func (r reviewer) Review(_ context.Context, token string) (string, error) {
	if u, ok := r[token]; ok {
		return u, nil
	}
	return "", ops.Unauthenticated("no")
}

func TestOnlyListedServiceAccountsReachTheOperationAndItIsOffWithoutAList(t *testing.T) {
	pool := storetest.New(t)
	clock := &store.Clock{}
	call := func(svc *forgecalls.Service, token string) int {
		body := `{"agent":"agents/dev","server":"github","tool":"list_pull_requests","arguments":{}}`
		r := httptest.NewRequest(http.MethodPost, "/forge/check", strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		svc.Handler().ServeHTTP(w, r)
		return w.Code
	}
	rv := reviewer{"good": "system:serviceaccount:proxy:mcp-login", "other": "system:serviceaccount:proxy:someone", "user": "alice"}
	on, err := forgecalls.New(forgecalls.Options{Pool: pool, Gate: &fakeGate{}, Changes: gitgate.NewRecords(pool, clock), Reviewer: rv, ServiceAccounts: []string{"proxy/mcp-login"}})
	if err != nil {
		t.Fatal(err)
	}
	off, err := forgecalls.New(forgecalls.Options{Pool: pool, Gate: &fakeGate{}, Changes: gitgate.NewRecords(pool, clock), Reviewer: rv})
	if err != nil {
		t.Fatal(err)
	}
	for token, want := range map[string]int{"good": 200, "other": 403, "user": 403, "wrong-audience": 401, "": 401} {
		if got := call(on, token); got != want {
			t.Errorf("token %q = %d, want %d", token, got, want)
		}
	}
	if got := call(off, "good"); got != 403 || off.Enabled() {
		t.Errorf("without a list: %d, enabled %v", got, off.Enabled())
	}
}

func TestHiddenPartsNeedAnAcknowledgementAndAMergeWithoutContentCannotBeApproved(t *testing.T) {
	w := newWorld(t)
	w.heads.hidden = 2
	held := w.check(t, merge(7, ""))
	if err := w.decide(t, held.ID, contract.DecisionApprove, ""); err == nil {
		t.Fatal("approved without acknowledging what is hidden")
	}
	a, _ := w.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: held.ID})
	if _, err := w.approvals.ApprovalDecide(person(t), contract.ApprovalDecideIn{ID: held.ID, Decision: contract.DecisionApprove, ExpectedHead: a.Forge.HeadSHA, AcknowledgeHidden: true}); err != nil {
		t.Fatal(err)
	}
	w.heads.reason = "too many changed files"
	again := w.check(t, merge(8, ""))
	if err := w.decide(t, again.ID, contract.DecisionApprove, ""); err == nil {
		t.Fatal("a merge without content was approved")
	}
	if a, _ := w.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: again.ID}); a.Forge.Approvable || !strings.Contains(a.Forge.Note, "too many changed files") {
		t.Fatalf("approval = %+v", a.Forge)
	}
}
