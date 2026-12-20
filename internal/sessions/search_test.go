package sessions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func searchFixture(t *testing.T) *Service {
	t.Helper()
	pool := storetest.New(t)
	ctx := t.Context()
	for _, s := range []struct{ id, agent, state, parent string }{
		{"a1", "agents/a", "idle", ""}, {"a1c", "agents/c", "idle", "a1"}, {"b1", "agents/b", "idle", ""}, {"gone", "agents/a", "deleted", ""},
	} {
		var parent any
		if s.parent != "" {
			parent = s.parent
		}
		if _, err := pool.Exec(ctx, `INSERT INTO sessions (id, name, agent, state, parent_session_id, root_session_id, creator, created_at, last_activity_at, origin)
			VALUES ($1, $1, $2, $3, $4, $1, '{}', $5, $5, 'console')`, s.id, s.agent, s.state, parent, t0); err != nil {
			t.Fatal(err)
		}
	}
	for i, it := range []struct{ session, text string }{
		{"a1", "deploy the helm chart"}, {"a1", "coverage is 100% done"}, {"a1", "file my_file.go"},
		{"a1c", "Deploy again"}, {"b1", "deploy from b"}, {"gone", "deploy lost"},
		{"a1", "token ghp_abcdefghijklmnopqrstuvwxyz0123456789 used to deploy"},
		{"a1", strings.Repeat("x", 400) + "needle" + strings.Repeat("y", 400)},
		{"a1", "coverage is 100 done"}, {"a1", "file myXfile.go"},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO session_items (session_id, item_id, seq, at, role, kind, text) VALUES ($1, $2, $3, $4, 'agent', 'text', $5)`,
			it.session, fmt.Sprintf("i%d", i), i+1, t0.Add(time.Duration(i)*time.Minute), it.text); err != nil {
			t.Fatal(err)
		}
	}
	return &Service{o: Options{Pool: pool, Mask: transcript.Mask}}
}

func search(t *testing.T, s *Service, ctx context.Context, in contract.SessionSearchIn) ([]string, ops.List[contract.SessionHit]) {
	t.Helper()
	out, err := s.SessionSearch(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	var items []string
	for _, h := range out.Items {
		items = append(items, h.ItemID)
	}
	return items, out
}

func TestSessionSearchMatchesFiltersAndEscapes(t *testing.T) {
	s := searchFixture(t)
	ctx := t.Context()
	got, out := search(t, s, ctx, contract.SessionSearchIn{Query: "DEPLOY"})
	if !slices.Equal(got, []string{"i6", "i4", "i3", "i0"}) {
		t.Fatalf("hits = %v", got)
	}
	h := out.Items[0]
	if h.SessionID != "a1" || h.Agent != (contract.AgentRef{Namespace: "agents", Name: "a"}) || h.SessionName != "a1" || h.Seq != 7 ||
		h.Role != contract.ItemFromAgent || h.Kind != contract.ItemText || !h.At.Equal(t0.Add(6*time.Minute)) {
		t.Fatalf("hit = %+v", h)
	}
	for q, want := range map[string][]string{"100%": {"i1"}, "% done": {"i1"}, "my_file": {"i2"}, `\`: nil} {
		if got, _ := search(t, s, ctx, contract.SessionSearchIn{Query: q}); !slices.Equal(got, want) {
			t.Errorf("%q = %v, want %v", q, got, want)
		}
	}
	if got, _ := search(t, s, ctx, contract.SessionSearchIn{Query: "deploy", Agent: "agents/b"}); !slices.Equal(got, []string{"i4"}) {
		t.Errorf("agent filter = %v", got)
	}
	if got, _ := search(t, s, ctx, contract.SessionSearchIn{Query: "deploy", Since: t0.Add(4 * time.Minute)}); !slices.Equal(got, []string{"i6", "i4"}) {
		t.Errorf("since filter = %v", got)
	}
}

func TestSessionSearchPagesWithTheCursor(t *testing.T) {
	s := searchFixture(t)
	var all []string
	in := contract.SessionSearchIn{Query: "deploy"}
	in.Limit = 3
	for range 5 {
		got, out := search(t, s, t.Context(), in)
		all = append(all, got...)
		if out.NextCursor == "" {
			break
		}
		in.Cursor = out.NextCursor
	}
	if !slices.Equal(all, []string{"i6", "i4", "i3", "i0"}) {
		t.Fatalf("pages gave %v", all)
	}
	in.Cursor = "bad"
	if _, err := s.SessionSearch(t.Context(), in); !isInvalid(err) {
		t.Fatalf("bad cursor: %v", err)
	}
}

func TestSessionSearchKeepsToTheScopeOfAnAgent(t *testing.T) {
	s := searchFixture(t)
	ctx := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorAgent, Subject: "session:a1", Name: "agents/a"})
	if got, _ := search(t, s, ctx, contract.SessionSearchIn{Query: "deploy"}); !slices.Equal(got, []string{"i6", "i3", "i0"}) {
		t.Fatalf("own scope = %v", got)
	}
	s.o.Reads = map[string][]string{"agents/a": {"agents/b"}}
	if got, _ := search(t, s, ctx, contract.SessionSearchIn{Query: "deploy"}); !slices.Equal(got, []string{"i6", "i4", "i3", "i0"}) {
		t.Fatalf("widened scope = %v", got)
	}
}

func TestSessionSearchMasksAndTrimsTheSnippet(t *testing.T) {
	s := searchFixture(t)
	_, out := search(t, s, t.Context(), contract.SessionSearchIn{Query: "ghp_abcdefghijklmnop"})
	if len(out.Items) != 1 || strings.Contains(out.Items[0].Snippet, "ghp_") || !strings.Contains(out.Items[0].Snippet, "[REDACTED:github]") {
		t.Fatalf("secret needle = %+v", out.Items)
	}
	_, out = search(t, s, t.Context(), contract.SessionSearchIn{Query: "NEEDLE"})
	if len(out.Items) != 1 || len([]rune(out.Items[0].Snippet)) > 300 || !strings.Contains(out.Items[0].Snippet, "xneedley") {
		t.Fatalf("long text snippet = %+v", out.Items)
	}
}

func TestSessionSearchRefusesABlankOrLongQuery(t *testing.T) {
	s := searchFixture(t)
	for _, q := range []string{"", "   ", strings.Repeat("q", 201)} {
		if _, err := s.SessionSearch(t.Context(), contract.SessionSearchIn{Query: q}); !isInvalid(err) {
			t.Errorf("query %q: err = %v", q, err)
		}
	}
}

func isInvalid(err error) bool {
	var e *ops.Error
	return errors.As(err, &e) && e.Code == ops.CodeInvalid
}

func TestSessionSearchFiltersByToolName(t *testing.T) {
	s := searchFixture(t)
	ctx := t.Context()
	for i, it := range []struct{ session, tool, text string }{
		{"a1", "session_list", "listing for deploy"}, {"b1", "session_items", ""}, {"a1", "run_get", "deploy run"}, {"a1c", "session", "plain"},
	} {
		if _, err := s.o.Pool.Exec(ctx, `INSERT INTO session_items (session_id, item_id, seq, at, role, kind, text, tool) VALUES ($1, $2, $3, $4, 'agent', 'tool_call', NULLIF($5, ''), jsonb_build_object('call_id', $2::text, 'name', $6::text))`,
			it.session, fmt.Sprintf("t%d", i), 100+i, t0.Add(time.Duration(20+i)*time.Minute), it.text, it.tool); err != nil {
			t.Fatal(err)
		}
	}
	for tool, want := range map[string][]string{"session_": {"t1", "t0"}, "session_*": {"t1", "t0"}, "run_get": {"t2"}, "session": {"t3"}} {
		if got, _ := search(t, s, ctx, contract.SessionSearchIn{Tool: tool}); !slices.Equal(got, want) {
			t.Errorf("tool %q = %v, want %v", tool, got, want)
		}
	}
	got, out := search(t, s, ctx, contract.SessionSearchIn{Tool: "session_", Query: "deploy"})
	if !slices.Equal(got, []string{"t0"}) || out.Items[0].SessionID != "a1" {
		t.Errorf("tool and query = %v", got)
	}
	if _, err := s.SessionSearch(ctx, contract.SessionSearchIn{Tool: strings.Repeat("t", 129)}); !isInvalid(err) {
		t.Errorf("long tool: err = %v", err)
	}
}
