package projects_test

import (
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func byID(t *testing.T, s *projects.Service) map[string]contract.ProjectInfo {
	t.Helper()
	out, err := s.ProjectList(t.Context(), contract.ProjectListIn{})
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]contract.ProjectInfo{}
	for _, p := range out.Items {
		m[p.ID] = p
	}
	return m
}

func newService(t *testing.T) (*projects.Service, *clock, func(sql string, args ...any)) {
	t.Helper()
	pool := storetest.New(t)
	c := &clock{now: time.Now()}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	s := projects.New(projects.Options{
		Titles:       map[string]string{"default": "Default", "mtg": "MTG"},
		Agents:       map[string]string{"kagent/a": "mtg"},
		Global:       map[string]config.GlobalAgent{"kagent/owner": {Grants: map[string]string{"*": "write"}}},
		Repositories: map[string]config.ProjectRepositories{"mtg": {GitHub: []string{"mtg-owner/*"}}},
		Store:        projects.NewStore(pool, c.Now),
	})
	t.Cleanup(pool.Close)
	return s, c, exec
}

func TestConsoleProjectsMergeWithDeclaredOnes(t *testing.T) {
	s, _, exec := newService(t)
	exec("INSERT INTO projects (id, title) VALUES ('blog', 'Blog')")
	exec("INSERT INTO project_repositories (forge, path, project_id) VALUES ('github', 'blog-owner/blog', 'blog')")

	got := byID(t, s)
	if got["blog"].ManagedBy != "console" || got["blog"].Title != "Blog" || got["blog"].Repositories.GitHub[0] != "blog-owner/blog" {
		t.Fatalf("blog = %+v", got["blog"])
	}
	if got["mtg"].ManagedBy != "helm" || got["mtg"].Repositories.GitHub[0] != "mtg-owner/*" {
		t.Fatalf("mtg = %+v", got["mtg"])
	}
	if !s.CanWrite("kagent/owner", "blog") {
		t.Fatal("a global agent with a * write grant cannot write a console project")
	}
	if s.ProjectOf("kagent/a") != "mtg" || s.ProjectOf("kagent/unknown") != "default" {
		t.Fatal("ProjectOf moved")
	}
}

func TestAConsoleRowWhoseIDIsDeclaredIsShadowed(t *testing.T) {
	s, _, exec := newService(t)
	exec("INSERT INTO projects (id, title) VALUES ('mtg', 'Console MTG')")
	exec("INSERT INTO project_repositories (forge, path, project_id) VALUES ('github', 'console-owner/x', 'mtg')")

	p := byID(t, s)["mtg"]
	if p.ManagedBy != "helm" || p.Title != "MTG" || !p.Shadowed || len(p.Repositories.GitHub) != 1 || p.Repositories.GitHub[0] != "mtg-owner/*" {
		t.Fatalf("mtg = %+v", p)
	}
	if all := s.AllRepositories(); len(all["mtg"].GitHub) != 1 || all["mtg"].GitHub[0] != "mtg-owner/*" {
		t.Fatalf("merged repositories = %+v", all)
	}
}

func TestStoreErrorsFailConsoleProjectsClosedAfterSixtySeconds(t *testing.T) {
	pool := storetest.New(t)
	c := &clock{now: time.Now()}
	if _, err := pool.Exec(t.Context(), "INSERT INTO projects (id, title) VALUES ('blog', 'Blog')"); err != nil {
		t.Fatal(err)
	}
	s := projects.New(projects.Options{
		Titles: map[string]string{"default": "Default", "mtg": "MTG"},
		Agents: map[string]string{"kagent/a": "mtg"},
		Global: map[string]config.GlobalAgent{"kagent/owner": {Grants: map[string]string{"*": "write"}}},
		Store:  projects.NewStore(pool, c.Now),
	})
	if _, ok := byID(t, s)["blog"]; !ok {
		t.Fatal("blog is missing while the store works")
	}
	pool.Close()

	c.now = c.now.Add(40 * time.Second)
	if _, ok := byID(t, s)["blog"]; !ok || !s.CanWrite("kagent/owner", "blog") {
		t.Fatal("the last good snapshot should serve for 60 s")
	}

	c.now = c.now.Add(30 * time.Second)
	got := byID(t, s)
	if _, ok := got["blog"]; ok || s.CanWrite("kagent/owner", "blog") {
		t.Fatal("a console project survived past 60 s of store errors")
	}
	if _, ok := got["mtg"]; !ok || !s.CanWrite("kagent/owner", "mtg") {
		t.Fatal("a declared project depends on the store")
	}
	if s.ProjectOf("kagent/a") != "mtg" {
		t.Fatalf("ProjectOf = %q", s.ProjectOf("kagent/a"))
	}
}
