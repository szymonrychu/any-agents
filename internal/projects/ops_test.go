package projects_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func opsService(t *testing.T) (*projects.Service, *pgxpool.Pool) {
	t.Helper()
	pool := storetest.New(t)
	s := projects.New(projects.Options{
		Titles:       map[string]string{"default": "Default", "mtg": "MTG"},
		Repositories: map[string]config.ProjectRepositories{"mtg": {GitHub: []string{"szymonrychu/*"}, GitLab: []string{"grp/exact"}}},
		Reserved:     []string{"default", "mtg", "retired"},
		Store:        projects.NewStore(pool, time.Now),
	})
	s.SetInUse(func(context.Context, string) ([]string, error) { return nil, nil })
	return s, pool
}

func repos(github ...string) contract.ProjectRepositories {
	return contract.ProjectRepositories{GitHub: github, GitLab: []string{}}
}

func code(err error) string {
	if e, ok := err.(*ops.Error); ok {
		return string(e.Code)
	}
	return "other:" + err.Error()
}

func TestProjectCreateRefusesReservedAndDeclaredRepositories(t *testing.T) {
	s, _ := opsService(t)
	for name, in := range map[string]contract.ProjectCreateIn{
		"reserved by the list":  {ID: "retired", Title: "R"},
		"declared id":           {ID: "mtg", Title: "R"},
		"wildcard owner":        {ID: "blog", Title: "B", Repositories: repos("szymonrychu/x")},
		"wildcard owner case":   {ID: "blog", Title: "B", Repositories: repos("SzymonRychu/X")},
		"declared exact gitlab": {ID: "blog", Title: "B", Repositories: contract.ProjectRepositories{GitLab: []string{"GRP/exact"}}},
		"empty title":           {ID: "blog", Title: " "},
		"a wildcard":            {ID: "blog", Title: "B", Repositories: repos("other/*")},
	} {
		if _, err := s.ProjectCreate(t.Context(), in); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := s.ProjectCreate(t.Context(), contract.ProjectCreateIn{ID: "blog", Title: "Blog", Repositories: repos("Free/Repo")}); err != nil {
		t.Fatal(err)
	}
	got := byID(t, s)["blog"]
	if got.ManagedBy != "console" || got.Repositories.GitHub[0] != "free/repo" {
		t.Fatalf("blog = %+v", got)
	}
}

func TestTwoConcurrentCreatesCannotShareARepository(t *testing.T) {
	s, _ := opsService(t)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, id := range []string{"one", "two"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.ProjectCreate(t.Context(), contract.ProjectCreateIn{ID: id, Title: id, Repositories: repos("shared/repo")})
		}()
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("errors = %v, %v", errs[0], errs[1])
	}
	for _, err := range errs {
		if err != nil && code(err) != string(ops.CodeConflict) {
			t.Fatalf("the loser got %v", err)
		}
	}
}

func TestProjectUpdateOfADeclaredProjectIsManagedByCode(t *testing.T) {
	s, _ := opsService(t)
	_, err := s.ProjectUpdate(t.Context(), contract.ProjectUpdateIn{ID: "mtg", Title: "New"})
	if code(err) != string(ops.CodeManagedByCode) {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.ProjectDelete(t.Context(), contract.ProjectDeleteIn{ID: "mtg"}); code(err) != string(ops.CodeManagedByCode) {
		t.Fatalf("delete err = %v", err)
	}
}

func TestProjectWritesAppendTheirEventsAndDeleteDropsAShadowedRow(t *testing.T) {
	s, pool := opsService(t)
	if _, err := s.ProjectCreate(t.Context(), contract.ProjectCreateIn{ID: "blog", Title: "Blog"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProjectUpdate(t.Context(), contract.ProjectUpdateIn{ID: "blog", Title: "Blog 2", Repositories: repos("a/b")}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO projects (id, title) VALUES ('mtg', 'shadow')"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProjectDelete(t.Context(), contract.ProjectDeleteIn{ID: "mtg"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProjectDelete(t.Context(), contract.ProjectDeleteIn{ID: "blog"}); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(t.Context(), "SELECT type, subject_id FROM events WHERE type LIKE 'project.%' ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var typ, id string
		if err := rows.Scan(&typ, &id); err != nil {
			t.Fatal(err)
		}
		got = append(got, typ+" "+id)
	}
	want := []string{"project.created blog", "project.updated blog", "project.deleted mtg", "project.deleted blog"}
	if len(got) != len(want) {
		t.Fatalf("events = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events = %v", got)
		}
	}
	if p := byID(t, s)["mtg"]; p.Shadowed || p.ManagedBy != "helm" {
		t.Fatalf("mtg after the shadow was dropped = %+v", p)
	}
}
