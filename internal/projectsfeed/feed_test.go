package projectsfeed_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/projectsfeed"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

type reviewer map[string]string

func (r reviewer) Review(_ context.Context, token string) (string, error) {
	if u, ok := r[token]; ok {
		return u, nil
	}
	return "", ops.Unauthenticated("unknown token")
}

func serve(t *testing.T) (*httptest.Server, func()) {
	t.Helper()
	pool := storetest.New(t)
	if _, err := pool.Exec(t.Context(), "INSERT INTO projects (id, title) VALUES ('blog', 'Blog')"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO project_repositories (forge, path, project_id) VALUES ('github', 'blog-owner/blog', 'blog')"); err != nil {
		t.Fatal(err)
	}
	svc := projects.New(projects.Options{
		Titles:       map[string]string{"default": "Default", "mtg": "MTG"},
		Agents:       map[string]string{"kagent/a": "mtg"},
		Global:       map[string]config.GlobalAgent{"kagent/owner": {Grants: map[string]string{"*": "write"}}},
		Repositories: map[string]config.ProjectRepositories{"mtg": {GitHub: []string{"mtg-owner/*"}}},
		Store:        projects.NewStore(pool, time.Now),
	})
	srv := httptest.NewServer(projectsfeed.Handler(projectsfeed.Options{Projects: svc, ServiceAccounts: []string{"rag/any-rag"},
		Reviewer: reviewer{"rag": "system:serviceaccount:rag:any-rag", "other": "system:serviceaccount:rag:any-sdd"}}))
	t.Cleanup(srv.Close)
	return srv, pool.Close
}

func get(t *testing.T, srv *httptest.Server, token string) *http.Response {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/projects", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestAnAllowlistedAccountGetsTheMergedBody(t *testing.T) {
	srv, _ := serve(t)
	resp := get(t, srv, "rag")
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var body struct {
		Projects map[string]struct {
			Title        string
			Agents       []string
			Repositories struct{ Github, Gitlab []string }
			Source       string
		}
		Global struct {
			Agents map[string]struct{ Grants map[string]string }
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	mtg, blog := body.Projects["mtg"], body.Projects["blog"]
	if mtg.Source != "helm" || len(mtg.Agents) != 1 || mtg.Agents[0] != "a" || mtg.Repositories.Github[0] != "mtg-owner/*" {
		t.Fatalf("mtg = %+v", mtg)
	}
	if blog.Source != "console" || blog.Title != "Blog" || blog.Repositories.Github[0] != "blog-owner/blog" {
		t.Fatalf("blog = %+v", blog)
	}
	if body.Global.Agents["kagent/owner"].Grants["*"] != "write" {
		t.Fatalf("global = %+v", body.Global)
	}
}

func TestAnotherAccountGetsForbidden(t *testing.T) {
	srv, _ := serve(t)
	if got := get(t, srv, "other").StatusCode; got != http.StatusForbidden {
		t.Fatalf("status = %d", got)
	}
}

func TestAStoreErrorIsNeverADeclaredOnlyAnswer(t *testing.T) {
	srv, closeStore := serve(t)
	if got := get(t, srv, "rag").StatusCode; got != 200 {
		t.Fatalf("status = %d", got)
	}
	closeStore()
	if got := get(t, srv, "rag").StatusCode; got != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", got)
	}
}
