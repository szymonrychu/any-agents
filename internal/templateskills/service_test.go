package templateskills

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/upstream"
)

func TestMain(m *testing.M) { kubetest.Main(m) }

type fakeSkills struct {
	needs map[string][]string
	tools map[string][]string
	seen  []string
	gone  []string
}

func digest(n string) string { return "sha256:" + strings.Repeat(fmt.Sprintf("%x", n[0]%16), 64) }

func (f *fakeSkills) Closure(_ context.Context, tenant string, names []string) ([]upstream.ClosureSkill, error) {
	f.seen = append(f.seen, tenant)
	for _, n := range names {
		if slices.Contains(f.gone, n) {
			return nil, &upstream.StatusError{Code: 404, Body: n + " not found"}
		}
	}
	var order []string
	required := map[string][]string{}
	var visit func(n string, by string)
	visit = func(n, by string) {
		if by != "" && !slices.Contains(required[n], by) {
			required[n] = append(required[n], by)
		}
		if slices.Contains(order, n) {
			return
		}
		for _, d := range f.needs[n] {
			visit(d, n)
		}
		order = append(order, n)
	}
	for _, n := range names {
		visit(n, "")
	}
	out := make([]upstream.ClosureSkill, len(order))
	for i, n := range order {
		out[i] = upstream.ClosureSkill{Name: n, Version: 1, Artifact: "reg/" + tenant + "/categories/eng@" + digest(n), ArtifactPath: n,
			Requested: slices.Contains(names, n), RequiredBy: required[n], Tools: f.tools[n]}
	}
	return out, nil
}

func (f *fakeSkills) Published(_ context.Context, _, category string) ([]string, error) {
	if category == "eng" {
		return []string{"a", "z"}, nil
	}
	return nil, nil
}

func gvr(plural string) schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: "api.kagent.dev", Version: "v1alpha3", Resource: plural}
}

type env struct {
	dyn dynamic.Interface
	ns  string
	svc *Service
	sk  *fakeSkills
}

func setup(t *testing.T, users map[string][]string, project string) env {
	t.Helper()
	dyn := dynamic.NewForConfigOrDie(kubetest.Config(t))
	ns := kubetest.Namespace(t)
	sk := &fakeSkills{needs: map[string][]string{"a": {"b"}, "b": {"c"}}}
	svc := New(Options{Access: kube.NewAccess(dyn, 0), Skills: sk, Namespace: ns, Prefix: "reg",
		Users:   func(plural, key string) []string { return users[plural+"/"+key] },
		Project: func(context.Context) (string, error) { return project, nil }})
	return env{dyn, ns, svc, sk}
}

func (e env) mk(t *testing.T, plural, kind, name string, spec map[string]any) {
	t.Helper()
	o := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": kind, "metadata": map[string]any{"name": name}, "spec": spec}}
	if _, err := e.dyn.Resource(gvr(plural)).Namespace(e.ns).Create(t.Context(), o, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func (e env) skills(t *testing.T, plural, name string, path ...string) []any {
	t.Helper()
	o, err := e.dyn.Resource(gvr(plural)).Namespace(e.ns).Get(t.Context(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got, _, _ := unstructured.NestedSlice(o.Object, path...)
	return got
}

func person() context.Context {
	return ops.WithActor(context.Background(), ops.Actor{Subject: "u1", Name: "Ada", Kind: ops.ActorPerson, Via: ops.ViaWeb, Roles: []ops.Role{ops.RoleAdmin}})
}

func agent() context.Context {
	return ops.WithActor(context.Background(), ops.Actor{Subject: "session:s1", Name: "kagent/dreamer", Kind: ops.ActorAgent, Via: ops.ViaMCP})
}

var pinned = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)

func TestAddWritesTheWholeClosureOnceAndKeepsWhatWasThere(t *testing.T) {
	e := setup(t, nil, "")
	existing := map[string]any{"name": "keep", "source": map[string]any{"oci": "reg/default/categories/eng@" + digest("k"), "path": "keep"}}
	e.mk(t, "agenttemplates", "AgentTemplate", "t", map[string]any{"skills": []any{existing}})
	before, _ := e.dyn.Resource(gvr("agenttemplates")).Namespace(e.ns).Get(t.Context(), "t", metav1.GetOptions{})

	out, err := e.svc.TemplateSkillsAdd(person(), contract.TemplateSkillsAddIn{Kind: "agenttemplate", Name: "t", Skills: []string{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	got := e.skills(t, "agenttemplates", "t", "spec", "skills")
	var names []string
	for _, g := range got {
		m := g.(map[string]any)
		names = append(names, m["name"].(string))
		if oci, _, _ := unstructured.NestedString(m, "source", "oci"); m["name"] != "keep" && !pinned.MatchString(oci) {
			t.Errorf("%v: oci %q is not digest pinned", m["name"], oci)
		}
	}
	if !slices.Equal(names, []string{"keep", "c", "b", "a"}) {
		t.Fatalf("skills = %v", names)
	}
	if len(out.Added) != 3 || out.Added[1].Name != "b" || !slices.Equal(out.Added[1].RequiredBy, []string{"a"}) {
		t.Errorf("added = %+v", out.Added)
	}
	after, _ := e.dyn.Resource(gvr("agenttemplates")).Namespace(e.ns).Get(t.Context(), "t", metav1.GetOptions{})
	if after.GetGeneration() != before.GetGeneration()+1 || out.ResourceVersion != after.GetResourceVersion() {
		t.Errorf("generation %d -> %d, version %q vs %q: not one write", before.GetGeneration(), after.GetGeneration(), out.ResourceVersion, after.GetResourceVersion())
	}

	again, err := e.svc.TemplateSkillsAdd(person(), contract.TemplateSkillsAddIn{Kind: "agenttemplate", Name: "t", Skills: []string{"a"}})
	if err != nil || len(again.Added) != 0 || !slices.Equal(again.Already, []string{"c", "b", "a"}) {
		t.Errorf("second add = %+v, %v", again, err)
	}
}

func TestAddExpandsCategoriesAndWritesInlineAgents(t *testing.T) {
	e := setup(t, nil, "")
	e.mk(t, "agents", "Agent", "inl", map[string]any{"harnessRef": map[string]any{"name": "h"}, "template": map[string]any{"inline": map[string]any{"description": "x"}}})
	if _, err := e.svc.TemplateSkillsAdd(person(), contract.TemplateSkillsAddIn{Kind: "agent", Name: "inl", Categories: []string{"eng"}}); err != nil {
		t.Fatal(err)
	}
	if got := e.skills(t, "agents", "inl", "spec", "template", "inline", "skills"); len(got) != 4 {
		t.Fatalf("inline skills = %v", got)
	}
}

func TestAddRefusesMoreThanFiftyEntries(t *testing.T) {
	e := setup(t, nil, "")
	var have []any
	for i := range 49 {
		have = append(have, map[string]any{"name": fmt.Sprintf("s%d", i), "source": map[string]any{"oci": "reg/default/categories/eng@" + digest("s"), "path": "x"}})
	}
	e.mk(t, "agenttemplates", "AgentTemplate", "full", map[string]any{"skills": have})
	_, err := e.svc.TemplateSkillsAdd(person(), contract.TemplateSkillsAddIn{Kind: "agenttemplate", Name: "full", Skills: []string{"a"}})
	if err == nil || !strings.Contains(err.Error(), "50") {
		t.Fatalf("err = %v", err)
	}
	if got := e.skills(t, "agenttemplates", "full", "spec", "skills"); len(got) != 49 {
		t.Errorf("a refused add wrote %d entries", len(got))
	}
}

func TestAnAgentIsHeldToTemplatesOfItsOwnProject(t *testing.T) {
	users := map[string][]string{}
	e := setup(t, users, "mtg")
	e.mk(t, "agenttemplates", "AgentTemplate", "mine", map[string]any{})
	e.mk(t, "agenttemplates", "AgentTemplate", "mixed", map[string]any{})
	users["agenttemplates/"+e.ns+"/mine"] = []string{"mtg"}
	users["agenttemplates/"+e.ns+"/mixed"] = []string{"mtg", "default"}

	if _, err := e.svc.TemplateSkillsAdd(agent(), contract.TemplateSkillsAddIn{Kind: "agenttemplate", Name: "mixed", Skills: []string{"a"}}); !isForbidden(err) {
		t.Fatalf("err = %v, want forbidden", err)
	}
	if got := e.skills(t, "agenttemplates", "mixed", "spec", "skills"); len(got) != 0 {
		t.Errorf("a refused agent wrote %v", got)
	}
	if _, err := e.svc.TemplateSkillsAdd(agent(), contract.TemplateSkillsAddIn{Kind: "agenttemplate", Name: "mine", Skills: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(e.sk.seen, []string{"mtg"}) {
		t.Errorf("closure tenants = %v", e.sk.seen)
	}
}

func TestASessionBoundToGlobalChangesNoTemplatesSkills(t *testing.T) {
	users := map[string][]string{}
	e := setup(t, users, "global")
	e.mk(t, "agenttemplates", "AgentTemplate", "dreamer", map[string]any{})
	users["agenttemplates/"+e.ns+"/dreamer"] = []string{"global"}

	if _, err := e.svc.TemplateSkillsAdd(agent(), contract.TemplateSkillsAddIn{Kind: "agenttemplate", Name: "dreamer", Skills: []string{"a"}}); !isForbidden(err) {
		t.Fatalf("add err = %v, want forbidden", err)
	}
	if _, err := e.svc.TemplateSkillsRemove(agent(), contract.TemplateSkillsRemoveIn{Kind: "agenttemplate", Name: "dreamer", Skills: []string{"a"}}); !isForbidden(err) {
		t.Fatalf("remove err = %v, want forbidden", err)
	}
	if got := e.skills(t, "agenttemplates", "dreamer", "spec", "skills"); len(got) != 0 {
		t.Errorf("a refused agent wrote %v", got)
	}
}

func TestListSaysWhatEachSkillIsRequiredBy(t *testing.T) {
	e := setup(t, nil, "")
	if _, err := e.svc.TemplateSkillsAdd(person(), contract.TemplateSkillsAddIn{Kind: "agent", Name: "x", Skills: []string{"a"}}); err == nil {
		t.Fatal("a missing object was accepted")
	}
	e.mk(t, "agenttemplates", "AgentTemplate", "t", map[string]any{})
	if _, err := e.svc.TemplateSkillsAdd(person(), contract.TemplateSkillsAddIn{Kind: "agenttemplate", Name: "t", Skills: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	out, err := e.svc.TemplateSkillsList(person(), contract.TemplateSkillsListIn{Kind: "agenttemplate", Name: "t"})
	if err != nil || len(out.Items) != 1 {
		t.Fatalf("list = %+v, %v", out, err)
	}
	by := map[string][]string{}
	for _, s := range out.Items[0].Skills {
		by[s.Name] = s.RequiredBy
	}
	if !slices.Equal(by["c"], []string{"b"}) || !slices.Equal(by["b"], []string{"a"}) || len(by["a"]) != 0 {
		t.Errorf("required_by = %v", by)
	}
}

func isForbidden(err error) bool {
	e, ok := err.(*ops.Error)
	return ok && e.Code == ops.CodeForbidden
}

func TestRemoveRefusesASkillThatAnAttachedOneNeeds(t *testing.T) {
	e := setup(t, nil, "")
	e.mk(t, "agenttemplates", "AgentTemplate", "t", map[string]any{})
	if _, err := e.svc.TemplateSkillsAdd(person(), contract.TemplateSkillsAddIn{Kind: "agenttemplate", Name: "t", Skills: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.TemplateSkillsRemove(person(), contract.TemplateSkillsRemoveIn{Kind: "agenttemplate", Name: "t", Skills: []string{"b"}})
	if err == nil || !strings.Contains(err.Error(), "a") || len(e.skills(t, "agenttemplates", "t", "spec", "skills")) != 3 {
		t.Fatalf("err = %v", err)
	}
	if e, ok := err.(*ops.Error); !ok || e.Code != ops.CodePreconditionFailed {
		t.Fatalf("err = %#v, want precondition_failed", err)
	}

	out, err := e.svc.TemplateSkillsRemove(person(), contract.TemplateSkillsRemoveIn{Kind: "agenttemplate", Name: "t", Skills: []string{"b"}, WithDependents: true})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.Removed, []string{"b", "a"}) {
		t.Errorf("removed = %v", out.Removed)
	}
	var left []string
	for _, g := range e.skills(t, "agenttemplates", "t", "spec", "skills") {
		left = append(left, g.(map[string]any)["name"].(string))
	}
	if !slices.Equal(left, []string{"c"}) {
		t.Errorf("left = %v", left)
	}
}

func TestAddReportsTheToolsTheTemplateDoesNotBind(t *testing.T) {
	e := setup(t, nil, "")
	e.sk.tools = map[string][]string{"a": {"gitlab/get_file_contents", "any-agents/template_skills_list", "any-agents/run_create"}}
	bind := func(server string, tools ...any) map[string]any {
		return map[string]any{"mcp": map[string]any{"server": map[string]any{"kind": "RemoteMCPServer", "name": server}, "tools": append([]any{}, tools...)}}
	}
	e.mk(t, "agenttemplates", "AgentTemplate", "explicit", map[string]any{"tools": []any{bind("any-agents", "template_skills_list")}})
	e.mk(t, "agenttemplates", "AgentTemplate", "whole", map[string]any{"tools": []any{bind("any-agents"), bind("gitlab")}})

	got, err := e.svc.TemplateSkillsAdd(person(), contract.TemplateSkillsAddIn{Kind: "agenttemplate", Name: "explicit", Skills: []string{"a"}})
	if err != nil || len(got.UnboundTools) != 1 || got.UnboundTools[0].Skill != "a" ||
		!slices.Equal(got.UnboundTools[0].Tools, []string{"gitlab/get_file_contents", "any-agents/run_create"}) {
		t.Fatalf("explicit = %+v, %v", got.UnboundTools, err)
	}
	got, err = e.svc.TemplateSkillsAdd(person(), contract.TemplateSkillsAddIn{Kind: "agenttemplate", Name: "whole", Skills: []string{"a"}})
	if err != nil || len(got.UnboundTools) != 0 {
		t.Fatalf("whole = %+v, %v", got.UnboundTools, err)
	}
}

func TestRemoveAndListHandleMixedTenantsGitAndDeletedSkills(t *testing.T) {
	e := setup(t, nil, "")
	e.sk.gone = []string{"gone"}
	oci := func(name, tenant string) map[string]any {
		return map[string]any{"name": name, "source": map[string]any{"oci": "reg/" + tenant + "/categories/eng@" + digest(name), "path": name}}
	}
	git := map[string]any{"name": "g", "source": map[string]any{"git": map[string]any{"url": "https://github.com/o/r", "commit": strings.Repeat("a", 40)}, "path": "g"}}
	e.mk(t, "agenttemplates", "AgentTemplate", "mix", map[string]any{"skills": []any{oci("a", "mtg"), oci("b", "mtg"), oci("d", "default"), git, oci("gone", "mtg")}})

	_, err := e.svc.TemplateSkillsRemove(person(), contract.TemplateSkillsRemoveIn{Kind: "agenttemplate", Name: "mix", Skills: []string{"b"}})
	if pe, ok := err.(*ops.Error); !ok || pe.Code != ops.CodePreconditionFailed || !strings.Contains(err.Error(), "a") {
		t.Fatalf("err = %v, want b refused naming a", err)
	}
	out, err := e.svc.TemplateSkillsRemove(person(), contract.TemplateSkillsRemoveIn{Kind: "agenttemplate", Name: "mix", Skills: []string{"gone", "g", "d"}})
	if err != nil || !slices.Equal(out.Removed, []string{"gone", "g", "d"}) {
		t.Fatalf("remove = %+v, %v", out, err)
	}
	if !slices.Contains(e.sk.seen, "default") || !slices.Contains(e.sk.seen, "mtg") {
		t.Errorf("closure tenants = %v", e.sk.seen)
	}

	e.mk(t, "agenttemplates", "AgentTemplate", "mix2", map[string]any{"skills": []any{oci("a", "mtg"), oci("b", "mtg"), oci("d", "default"), git, oci("gone", "mtg")}})
	list, err := e.svc.TemplateSkillsList(person(), contract.TemplateSkillsListIn{Kind: "agenttemplate", Name: "mix2"})
	if err != nil || len(list.Items) != 1 || list.Items[0].NeedsError != "" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	for _, sk := range list.Items[0].Skills {
		if sk.Name == "b" && !slices.Equal(sk.RequiredBy, []string{"a"}) {
			t.Errorf("b required_by = %v", sk.RequiredBy)
		}
	}
}
