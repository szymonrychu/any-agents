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
	"github.com/szymonrychu/any-agents/internal/signin"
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

	base      string
	forbidden bool
	resolved  string
	project   string
	noProject bool
	session   string
}

func (h *fakeGate) ForgeHeadGet(_ context.Context, in gitgate.HeadIn) (gitgate.Head, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.session = in.Session
	if h.down {
		return gitgate.Head{}, ops.Unavailable("no answer")
	}
	if h.forbidden {
		return gitgate.Head{}, ops.NotFound("no Repository object lets this agent use %s", in.Repository)
	}
	base := h.base
	if base == "" {
		base = "main"
	}
	return gitgate.Head{Found: true, SHA: h.sha, Title: "Fix the lease", Base: base, Repository: h.resolved, Project: h.projectOrDefault(), Link: "https://forge.example.com/" + in.Repository}, nil
}

func (h *fakeGate) projectOrDefault() string {
	if h.noProject {
		return ""
	}
	if h.project == "" {
		return "default"
	}
	return h.project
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

func merge(number int, extra string) forgecalls.Request { return mergeAt(number, "aaaa", extra) }

func mergeAt(number int, sha, extra string) forgecalls.Request {
	return forgecalls.Request{Agent: "agents/dev", Server: "github", Tool: "merge_pull_request",
		Arguments: json.RawMessage(`{"owner":"example-owner","repo":"app-a","pullNumber":` + itoa(number) + `,"expectedHeadSha":"` + sha + `"` + extra + `}`)}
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

func TestAMovedHeadVoidsTheApprovalAndARetargetedRequestToo(t *testing.T) {
	w := newWorld(t)
	held := w.check(t, merge(7, ""))
	if err := w.decide(t, held.ID, contract.DecisionApprove, ""); err != nil {
		t.Fatal(err)
	}
	w.heads.set("bbbb")
	if got := w.check(t, merge(7, "")); got.Result != "refused" || !strings.Contains(got.Text, "expectedHeadSha") || !strings.Contains(got.Text, "bbbb") {
		t.Fatalf("after the move = %+v", got)
	}
	fresh := w.check(t, mergeAt(7, "bbbb", ""))
	if fresh.Result != "held" || fresh.ID == held.ID {
		t.Fatalf("the new head = %+v", fresh)
	}
	if err := w.decide(t, fresh.ID, contract.DecisionApprove, ""); err != nil {
		t.Fatal(err)
	}
	w.heads.base = "release"
	again := w.check(t, mergeAt(7, "bbbb", ""))
	if again.Result != "held" || again.ID == fresh.ID {
		t.Fatalf("after the retarget = %+v", again)
	}
	if old, _ := w.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: fresh.ID}); old.State != contract.ApprovalSuperseded {
		t.Fatalf("old state %s", old.State)
	}
}

func TestAnArgumentThatIsNotListedOrNotBoundIsRefused(t *testing.T) {
	w := newWorld(t)
	for name, r := range map[string]forgecalls.Request{
		"an unknown key":           merge(7, `,"bogus":1`),
		"no expected head":         {Agent: "agents/dev", Server: "github", Tool: "merge_pull_request", Arguments: json.RawMessage(`{"owner":"o","repo":"r","pullNumber":7}`)},
		"another head":             mergeAt(7, "cccc", ""),
		"another project":          {Agent: "agents/dev", Server: "gitlab", Tool: "create_merge_request", Arguments: json.RawMessage(`{"project_id":"g/p","target_project_id":"g/other","title":"t","source_branch":"a","target_branch":"main"}`)},
		"a title that is too long": open(strings.Repeat("x", 301)),
	} {
		if got := w.check(t, r); got.Result != "refused" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := w.check(t, merge(7, "")); got.Result != "held" {
		t.Fatalf("the right call = %+v", got)
	}
	if got := w.check(t, merge(8, `,"merge_method":"squash"`)); got.Result != "held" {
		t.Fatalf("a listed option = %+v", got)
	} else if a, _ := w.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: got.ID}); len(a.Forge.Options) != 1 || a.Forge.Options[0].Name != "merge_method" || a.Forge.Options[0].Value != "squash" || a.Forge.Base != "main" {
		t.Fatalf("shown = %+v", a.Forge)
	}
}

func TestARepositoryTheAgentMayNotUseIsRefusedAndAnOpenCallWithoutAHeadCannotBeApproved(t *testing.T) {
	w := newWorld(t)
	w.heads.forbidden = true
	if got := w.check(t, open("Fix")); got.Result != "refused" {
		t.Fatalf("a repository that is not the agent's = %+v", got)
	}
	w.heads.forbidden, w.heads.down = false, true
	held := w.check(t, open("Fix"))
	if held.Result != "held" {
		t.Fatalf("answer = %+v", held)
	}
	if err := w.decide(t, held.ID, contract.DecisionApprove, ""); err == nil {
		t.Fatal("an opening without a known head was approved")
	}
}

func TestAnAgentOfAnotherProjectIsRefusedTheRepository(t *testing.T) {
	w := newWorld(t)
	w.heads.project = "a"
	if got := w.check(t, open("Fix")); got.Result != "refused" {
		t.Fatalf("a repository of another project = %+v", got)
	}
}

func TestAHeadThatNamesNoProjectIsRefused(t *testing.T) {
	w := newWorld(t)
	w.heads.noProject = true
	if got := w.check(t, open("Fix")); got.Result != "refused" {
		t.Fatalf("a head without a project = %+v", got)
	}
}

func TestANumericGitlabProjectIsShownAsItsPathThatTheGateResolved(t *testing.T) {
	w := newWorld(t)
	w.heads.resolved = "example-group/app-a"
	got := w.check(t, forgecalls.Request{Agent: "agents/dev", Server: "gitlab", Tool: "create_merge_request",
		Arguments: json.RawMessage(`{"project_id":"42","title":"t","source_branch":"a","target_branch":"main"}`)})
	if got.Result != "held" {
		t.Fatalf("answer = %+v", got)
	}
	if a, _ := w.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: got.ID}); a.Forge.Repository != "example-group/app-a" {
		t.Fatalf("repository = %q", a.Forge.Repository)
	}
}

func TestACommentOfThePersonReachesTheAgentWithTheRefusal(t *testing.T) {
	w := newWorld(t)
	held := w.check(t, merge(7, ""))
	a, _ := w.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: held.ID})
	if _, err := w.pool.Exec(t.Context(), `INSERT INTO change_comments (change_id, path, side, line, body, head_sha, author, created_at) VALUES ($1::bigint, 'a.go', 'new', 3, 'use the lease here', 'aaaa', '{}', now())`, a.ChangeID); err != nil {
		t.Fatal(err)
	}
	if err := w.decide(t, held.ID, contract.DecisionReject, "not like this"); err != nil {
		t.Fatal(err)
	}
	if got := w.check(t, merge(7, "")); got.Result != "refused" || !strings.Contains(got.Text, "not like this") || !strings.Contains(got.Text, "a.go:3: use the lease here") {
		t.Fatalf("refusal = %+v", got)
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

func TestAnErrorOfTheOperationNeverReadsAsAllow(t *testing.T) {
	w := newWorld(t)
	svc, _ := forgecalls.New(forgecalls.Options{Pool: w.pool, Gate: w.heads, Changes: gitgate.NewRecords(w.pool, &store.Clock{}), Reviewer: reviewer{"good": "system:serviceaccount:proxy:mcp-login"}, ServiceAccounts: []string{"proxy/mcp-login"}})
	for _, body := range []string{`not json`, `{"agent":"a","server":"s","tool":"x"}`} {
		r := httptest.NewRequest(http.MethodPost, "/forge/check", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer good")
		rec := httptest.NewRecorder()
		svc.Handler().ServeHTTP(rec, r)
		var got struct{ Result string }
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code == 200 || got.Result != "refused" {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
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

type actors map[string]signin.AgentIdentity

func (a actors) Resolve(_ context.Context, token string) (signin.AgentIdentity, error) {
	if id, ok := a[token]; ok {
		return id, nil
	}
	return signin.AgentIdentity{}, signin.ErrUnknownAgent
}

func TestAGlobalAgentIsHeldToTheProjectOfTheSessionOfItsToken(t *testing.T) {
	pool := storetest.New(t)
	clock := &store.Clock{}
	for id, project := range map[string]string{"s-a": "a", "s-b": "b"} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
			VALUES ($1, $1, 'agents/dev', 'idle', $1, '{}', now(), now(), 'console', $2)`, id, project); err != nil {
			t.Fatal(err)
		}
	}
	heads := &fakeGate{sha: "aaaa", pool: pool, project: "a"}
	svc, err := forgecalls.New(forgecalls.Options{Pool: pool, Clock: clock, Gate: heads, Changes: gitgate.NewRecords(pool, clock), Reviewer: reviewer{"good": "system:serviceaccount:proxy:mcp-login"},
		ServiceAccounts: []string{"proxy/mcp-login"}, ProjectOf: func(string) string { return "global" },
		Actors: actors{"tok-a": {Namespace: "agents", Name: "dev", Session: "s-a"}, "tok-b": {Namespace: "agents", Name: "dev", Session: "s-b"}, "tok-other": {Namespace: "agents", Name: "other", Session: "s-a"}}})
	if err != nil {
		t.Fatal(err)
	}
	call := func(token string) (int, string) {
		body := `{"agent":"agents/dev","server":"github","tool":"create_pull_request","arguments":{"owner":"example-owner","repo":"app-a","title":"Fix","head":"agent/lease","base":"main","body":"text"}}`
		r := httptest.NewRequest(http.MethodPost, "/forge/check", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer good")
		if token != "" {
			r.Header.Set("X-Actor-Token", token)
		}
		w := httptest.NewRecorder()
		svc.Handler().ServeHTTP(w, r)
		var got struct{ Result string }
		_ = json.Unmarshal(w.Body.Bytes(), &got)
		return w.Code, got.Result
	}
	if code, result := call("tok-a"); code != 200 || result != "held" || heads.session != "s-a" {
		t.Fatalf("session bound to a: %d %s, gate saw session %q", code, result, heads.session)
	}
	for _, token := range []string{"tok-b", "", "tok-other", "unknown"} {
		if code, result := call(token); result != "refused" {
			t.Errorf("token %q: %d %s", token, code, result)
		}
	}
}
