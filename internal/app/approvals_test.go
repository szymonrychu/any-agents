package app_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
	"github.com/szymonrychu/any-agents/internal/store"
)

func TestAPersonDecidesWhatARunningSessionAsks(t *testing.T) {
	w := newWorld(t, 4)
	type reply struct {
		answers [][]string
		tools   []fakekagent.Decision
	}
	replies := make(chan reply, 1)
	w.fake.OnTurn(func(tn fakekagent.Turn) {
		answers, err := tn.Ask(fakekagent.Question{Text: "which one?", Choices: []string{"a", "b"}})
		if err != nil {
			return
		}
		tools, err := tn.AskApproval("bash")
		if err != nil {
			return
		}
		replies <- reply{answers, tools}
		tn.Finish()
	})
	r := w.start(t, nil)
	id := createRun(t, r, "ask")
	pending := func(kind string) map[string]any {
		t.Helper()
		var a map[string]any
		eventually(t, "a "+kind, func() bool {
			items := list(r.must(t, "GET", "/approvals?state=pending", nil), "items")
			if len(items) != 1 {
				return false
			}
			a = items[0].(map[string]any)
			return str(a, "kind") == kind
		})
		return a
	}
	q := pending("question")
	if run := r.run(id); str(run, "approval_id") != str(q, "id") || str(q, "run_id") != id || str(run, "state") != "waiting_input" {
		t.Fatalf("run %v, question %v", run, q)
	}
	if code, _ := r.call("POST", "/approvals/"+str(q, "id")+"/decision", map[string]any{"decision": "approve"}); code != 400 {
		t.Fatalf("no answer = %d", code)
	}
	r.must(t, "POST", "/approvals/"+str(q, "id")+"/decision", map[string]any{"decision": "approve", "answers": []any{map[string]any{"question_id": "q1", "values": []string{"b"}}}})
	tool := pending("tool")
	r.tool(t, "approval_decide", map[string]any{"id": str(tool, "id"), "decision": "reject", "comment": "not today"})
	if code, _ := r.call("POST", "/approvals/"+str(tool, "id")+"/decision", map[string]any{"decision": "approve"}); code != 409 {
		t.Fatalf("a second decision = %d", code)
	}
	got := <-replies
	if !reflect.DeepEqual(got.answers, [][]string{{"b"}}) || len(got.tools) != 1 || got.tools[0].Approved || !strings.Contains(got.tools[0].Reason, "not today") {
		t.Fatalf("kagent got %+v", got)
	}
	r.waitRun(t, id, "succeeded")
	if n := len(list(r.must(t, "GET", "/approvals?state=pending", nil), "items")); n != 0 {
		t.Fatalf("%d approvals stay open", n)
	}
}

func (r *replica) refused(t *testing.T, name, path string, in map[string]any, code string) {
	t.Helper()
	body := map[string]any{}
	for k, v := range in {
		if k != "id" {
			body[k] = v
		}
	}
	if _, out := r.call("POST", path, body); str(out, "error", "code") != code {
		t.Errorf("%v over HTTP = %v, want %s", in, out, code)
	}
	cs, err := r.connect("")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: in})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(textOf(res), `"code":"`+code+`"`) {
		t.Errorf("%v over MCP = %s, want %s", in, textOf(res), code)
	}
}

func TestAPushIsApprovedOnlyAtTheHeadThatWasReviewedAndWithWhatIsHiddenAccepted(t *testing.T) {
	r := newWorld(t, 4).start(t, nil)
	head := strings.Repeat("a", 40)
	var a contract.Approval
	if err := store.InTx(t.Context(), r.Pool, func(tx pgx.Tx) (err error) {
		var change string
		if err := tx.QueryRow(t.Context(), `INSERT INTO changes (session_id, agent, repository, repo_url, ref, head_sha, state, title, hidden, created_at)
			VALUES ('s1', 'agents/chat', 'o/a', 'https://forge.example.com/o/a', 'refs/heads/x', $1, 'pending', 'x', '{"count": 1, "places": []}', now()) RETURNING id::text`, head).Scan(&change); err != nil {
			return err
		}
		if a, err = approval.Create(t.Context(), tx, nil, store.System, approval.Request{Kind: contract.ApprovalPush, SessionID: "s1", Title: "x", ChangeID: change}); err != nil {
			return err
		}
		_, err = tx.Exec(t.Context(), "UPDATE changes SET approval_id = $1::bigint WHERE id = $2::bigint", a.ID, change)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	path := "/approvals/" + a.ID + "/decision"
	r.refused(t, "approval_decide", path, map[string]any{"id": a.ID, "decision": "approve", "acknowledge_hidden": true}, "invalid")
	r.refused(t, "approval_decide", path, map[string]any{"id": a.ID, "decision": "approve", "acknowledge_hidden": true, "expected_head": strings.Repeat("b", 40)}, "conflict")
	r.refused(t, "approval_decide", path, map[string]any{"id": a.ID, "decision": "approve", "expected_head": head}, "conflict")
	if got := r.must(t, "GET", "/changes/"+a.ChangeID, nil); str(got, "state") != "pending" {
		t.Fatalf("change = %v", got)
	}
	good := map[string]any{"decision": "approve", "expected_head": head, "acknowledge_hidden": true}
	r.must(t, "POST", path, good)
	if got := r.must(t, "GET", "/changes/"+a.ChangeID, nil); str(got, "state") != "approved" {
		t.Fatalf("change = %v", got)
	}
	good["id"] = a.ID
	r.refused(t, "approval_decide", path, good, "conflict")
	if code, out := r.call("GET", "/changes/"+a.ChangeID+"/file?path=x", nil); code != 503 {
		t.Fatalf("the content without a gate = %d %v", code, out)
	}
}

func TestAnAgentNeverDecidesAnApproval(t *testing.T) {
	p := signintest.NewProvider(t)
	p.AddUser("ada", "Ada", "admins")
	w := newWorld(t, 4)
	r := w.start(t, oidcEnv(p))
	tok := signintest.ActorJWT("actor/agents/a1", map[string]any{"aud": []string{"kagent-agent-info", brand.Name}, "exp": time.Now().Add(time.Hour).Unix(), "groups": []string{"admins"}})
	w.fake.AddActorToken(tok, "agents", "chat", "uid", "s1")
	agent, person := bearer(tok), bearer(p.Sign(p.Claims("ada", "api", "web")))
	var a contract.Approval
	if err := store.InTx(t.Context(), r.Pool, func(tx pgx.Tx) (err error) {
		a, err = approval.Create(t.Context(), tx, nil, store.System, approval.Request{Kind: contract.ApprovalTool, SessionID: "s1", Title: "x"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	path := httpapi.Prefix + "/approvals/" + a.ID
	if code := r.as(t, agent, "POST", path+"/decision", `{"decision":"approve"}`); code != 403 {
		t.Errorf("an agent decided over HTTP = %d", code)
	}
	cs, err := r.connect(agent)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	if res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "approval_decide", Arguments: map[string]any{"id": a.ID, "decision": "approve"}}); err == nil && !res.IsError {
		t.Errorf("an agent decided over MCP: %s", textOf(res))
	}
	var state string
	if err := r.Pool.QueryRow(t.Context(), "SELECT state FROM approvals WHERE id = $1::bigint", a.ID).Scan(&state); err != nil || state != "pending" {
		t.Errorf("the approval is %s, err %v", state, err)
	}
	if code := r.as(t, person, "GET", path, ""); code != 200 {
		t.Errorf("a person reads it = %d", code)
	}
}
