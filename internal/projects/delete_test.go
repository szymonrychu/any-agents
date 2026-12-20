package projects_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

type fakeInUse struct {
	names []string
	err   error
}

func (f *fakeInUse) list(context.Context, string) ([]string, error) { return f.names, f.err }

func TestProjectDeleteIsDecidedInTheDatabaseAndTheCluster(t *testing.T) {
	pool := storetest.New(t)
	use := &fakeInUse{}
	s := projects.New(projects.Options{Titles: map[string]string{"default": "Default"}, Store: projects.NewStore(pool, time.Now)})
	s.SetInUse(use.list)
	q, err := queue.New(pool, &store.Clock{}, queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	q.SetDeclared(func(id string) bool { return id == "default" })
	if _, err := s.ProjectCreate(t.Context(), contract.ProjectCreateIn{ID: "blog", Title: "Blog"}); err != nil {
		t.Fatal(err)
	}
	res, err := q.Enqueue(t.Context(), store.Actor{Subject: "t", Kind: "person", Via: "api"}, queue.EnqueueInput{Agent: "kagent/a", Source: "manual", Prompt: "p", ProjectID: "blog"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.ProjectDelete(t.Context(), contract.ProjectDeleteIn{ID: "blog"}); code(err) != string(ops.CodePreconditionFailed) {
		t.Fatalf("delete with a queued run: %v", err)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE runs SET state = 'succeeded' WHERE id = $1", res.Run.ID); err != nil {
		t.Fatal(err)
	}
	use.names = []string{"Schedule nightly"}
	if _, err := s.ProjectDelete(t.Context(), contract.ProjectDeleteIn{ID: "blog"}); code(err) != string(ops.CodePreconditionFailed) {
		t.Fatalf("delete with a schedule: %v", err)
	}
	use.names, use.err = nil, errors.New("api server down")
	if _, err := s.ProjectDelete(t.Context(), contract.ProjectDeleteIn{ID: "blog"}); code(err) != string(ops.CodeUnavailable) {
		t.Fatalf("delete with the cluster unreadable: %v", err)
	}
	use.err = nil
	if _, err := s.ProjectDelete(t.Context(), contract.ProjectDeleteIn{ID: "blog"}); err != nil {
		t.Fatal(err)
	}
	var runs int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM runs WHERE project_id = 'blog'").Scan(&runs); err != nil || runs != 1 {
		t.Fatalf("the run rows after the delete = %d (%v)", runs, err)
	}
	if _, ok := byID(t, s)["blog"]; ok {
		t.Fatal("blog is still listed")
	}
}

func TestSchedulesRepositoriesAndWebhookRulesNameTheirProject(t *testing.T) {
	gv := v1alpha1.GroupVersion
	obj := func(kind, name string, spec map[string]any) *unstructured.Unstructured {
		return &unstructured.Unstructured{Object: map[string]any{"apiVersion": gv.String(), "kind": kind,
			"metadata": map[string]any{"name": name, "namespace": "ns"}, "spec": spec}}
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{
		gv.WithResource("repositories"): "RepositoryList", gv.WithResource("schedules"): "ScheduleList", gv.WithResource("webhooks"): "WebhookList"},
		obj("Repository", "r1", map[string]any{"project": "blog"}),
		obj("Schedule", "s1", map[string]any{"project": "other"}),
		obj("Schedule", "s2", map[string]any{}),
		obj("Webhook", "w1", map[string]any{"rules": []any{map[string]any{"agent": "a"}, map[string]any{"agent": "b", "project": "blog"}}}),
		obj("Schedule", "s3", map[string]any{"agent": "u"}),
		obj("Repository", "r2", map[string]any{"agents": []any{"kagent/b"}, "gate": []any{map[string]any{"requesterAgents": []any{"kagent/u"}}}}),
	)
	got, err := projects.ClusterInUse(dyn, "ns")(t.Context(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"Repository r1", "Webhook w1"}) {
		t.Fatalf("in use by %v", got)
	}
	got, err = projects.ClusterAgentInUse(dyn, "ns")(t.Context(), "kagent/u")
	if err != nil || !slices.Equal(got, []string{"Repository r2", "Schedule s3"}) {
		t.Fatalf("agent named by %v (%v)", got, err)
	}
}
