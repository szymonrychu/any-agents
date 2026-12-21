package controllers_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

func TestMain(m *testing.M) { kubetest.Main(m) }

const group = "console.szymonrychu.github.io"

func gvr(plural string) schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: group, Version: "v1alpha1", Resource: plural}
}

type rig struct {
	dyn   dynamic.Interface
	ns    string
	c     *controllers.Controllers
	repos *atomic.Pointer[map[string]config.ProjectRepositories]
}

func start(t *testing.T) *rig {
	return startWith(t, nil, func(d dynamic.Interface) dynamic.Interface { return d })
}

func startWith(t *testing.T, kinds []string, wrap func(dynamic.Interface) dynamic.Interface) *rig {
	t.Helper()
	dyn := dynamic.NewForConfigOrDie(kubetest.Config(t))
	ns := kubetest.Namespace(t)
	repos := &atomic.Pointer[map[string]config.ProjectRepositories]{}
	repos.Store(&map[string]config.ProjectRepositories{"default": {GitHub: []string{"example-owner/*"}}, "beta": {GitHub: []string{"b-owner/app"}}})
	c, err := controllers.New(controllers.Options{Kinds: kinds, Dyn: wrap(dyn), Namespace: ns, AgentNamespace: "kagent", Resync: time.Second,
		ProjectOf: func(agent string) string {
			if agent == "kagent/stranger" {
				return "beta"
			}
			if agent == "kagent/dreamer" {
				return config.GlobalProject
			}
			return "default"
		},
		CanBindGlobal: func(agent string) bool { return agent == "kagent/dreamer" },
		Repositories:  func() map[string]config.ProjectRepositories { return *repos.Load() }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	waitCtx, wcancel := context.WithTimeout(ctx, 20*time.Second)
	defer wcancel()
	if err := c.WaitSynced(waitCtx); err != nil {
		t.Fatal(err)
	}
	return &rig{dyn: dyn, ns: ns, c: c, repos: repos}
}

func example(t *testing.T, file string) *unstructured.Unstructured {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "v1alpha1", "examples", file))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return &unstructured.Unstructured{Object: m}
}

func (r *rig) create(t *testing.T, plural string, o *unstructured.Unstructured) *unstructured.Unstructured {
	t.Helper()
	got, err := r.dyn.Resource(gvr(plural)).Namespace(r.ns).Create(t.Context(), o, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (r *rig) secret(t *testing.T, name string, data map[string]any) {
	t.Helper()
	s := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": name}, "stringData": data}}
	if _, err := r.dyn.Resource(schema.GroupVersionResource{Version: "v1", Resource: "secrets"}).Namespace(r.ns).Create(t.Context(), s, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
}

type cond struct{ Status, Reason, Message string }

// ready waits for the Ready condition of an object to describe its current generation.
func (r *rig) ready(t *testing.T, plural, name string, want func(cond) bool) cond {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var last cond
	for time.Now().Before(deadline) {
		o, err := r.dyn.Resource(gvr(plural)).Namespace(r.ns).Get(t.Context(), name, metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		observed, _, _ := unstructured.NestedInt64(o.Object, "status", "observedGeneration")
		list, _, _ := unstructured.NestedSlice(o.Object, "status", "conditions")
		for _, e := range list {
			m := e.(map[string]any)
			if m["type"] != "Ready" {
				continue
			}
			last = cond{m["status"].(string), m["reason"].(string), m["message"].(string)}
			og, _ := m["observedGeneration"].(int64)
			if observed == o.GetGeneration() && og == o.GetGeneration() && want(last) {
				return last
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s/%s never got the wanted Ready condition, last %+v", plural, name, last)
	return last
}

func isReady(c cond) bool { return c.Status == "True" }
func notReady(reason string) func(cond) bool {
	return func(c cond) bool { return c.Status == "False" && c.Reason == reason }
}

func goodSecret() map[string]any {
	return map[string]any{"WEBHOOK_SECRET": strings.Repeat("s", 40)}
}

func TestAWebhookIsReadyOnlyWhenItsSpecPolicyAndSecretAreGood(t *testing.T) {
	r := start(t)
	r.create(t, "webhooks", example(t, "webhook-github.yaml"))
	r.ready(t, "webhooks", "github", notReady("PolicyNotFound"))
	for _, p := range []string{"reviewer-limits", "implementor-limits"} {
		o := example(t, "runpolicy-reviewer.yaml")
		o.SetName(p)
		r.create(t, "runpolicies", o)
	}
	r.ready(t, "webhooks", "github", notReady("SecretNotFound"))
	r.secret(t, "github-webhook", map[string]any{"WEBHOOK_SECRET": "short"})
	r.ready(t, "webhooks", "github", notReady("SecretTooShort"))

	// A new secret value is noticed at the next resync, without any change to the Webhook.
	s := r.dyn.Resource(schema.GroupVersionResource{Version: "v1", Resource: "secrets"}).Namespace(r.ns)
	if _, err := s.Patch(t.Context(), "github-webhook", "application/merge-patch+json", []byte(`{"stringData":{"WEBHOOK_SECRET":"`+strings.Repeat("s", 40)+`"}}`), metav1.PatchOptions{}); err != nil {
		t.Fatal(err)
	}
	r.ready(t, "webhooks", "github", isReady)

	// A spec that the schema accepts and the rules refuse says why, and moves observedGeneration.
	h, err := r.dyn.Resource(gvr("webhooks")).Namespace(r.ns).Get(t.Context(), "github", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rules, _, _ := unstructured.NestedSlice(h.Object, "spec", "rules")
	rules[0].(map[string]any)["prompt"] = "{{.Title}}"
	_ = unstructured.SetNestedSlice(h.Object, rules, "spec", "rules")
	if _, err := r.dyn.Resource(gvr("webhooks")).Namespace(r.ns).Update(t.Context(), h, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	c := r.ready(t, "webhooks", "github", notReady("InvalidSpec"))
	if !strings.Contains(c.Message, "Title") {
		t.Fatalf("message: %q", c.Message)
	}
}

func TestStatusIsWrittenOnlyWhenItChanges(t *testing.T) {
	r := start(t)
	o := example(t, "schedule-nightly.yaml")
	o.SetName("nightly")
	_ = unstructured.SetNestedField(o.Object, nil, "spec", "policyRef")
	unstructured.RemoveNestedField(o.Object, "spec", "policyRef")
	r.create(t, "schedules", o)
	r.ready(t, "schedules", "nightly", isReady)
	first, _ := r.dyn.Resource(gvr("schedules")).Namespace(r.ns).Get(t.Context(), "nightly", metav1.GetOptions{})
	time.Sleep(3 * time.Second) // three resyncs
	second, _ := r.dyn.Resource(gvr("schedules")).Namespace(r.ns).Get(t.Context(), "nightly", metav1.GetOptions{})
	if first.GetResourceVersion() != second.GetResourceVersion() {
		t.Fatalf("the controller kept writing: %s then %s", first.GetResourceVersion(), second.GetResourceVersion())
	}
}

func TestAScheduleWithABadCronIsNotReady(t *testing.T) {
	r := start(t)
	o := example(t, "schedule-nightly.yaml")
	o.SetName("bad")
	unstructured.RemoveNestedField(o.Object, "spec", "policyRef")
	_ = unstructured.SetNestedField(o.Object, "99 99 * * *", "spec", "schedule")
	r.create(t, "schedules", o)
	c := r.ready(t, "schedules", "bad", notReady("InvalidSpec"))
	if c.Message == "" {
		t.Fatal("no message")
	}
}

func TestAScheduleOfAGlobalAgentNeedsAProjectAndOthersKeepTheirOwn(t *testing.T) {
	r := start(t)
	for name, c := range map[string]struct {
		agent, project, reason string
	}{
		"global-bare": {"dreamer", "", "WrongProject"}, "global-unknown": {"dreamer", "nowhere", "WrongProject"}, "global-ok": {"dreamer", "default", ""}, "global-self": {"dreamer", "global", ""},
		"project-other": {"reviewer", "beta", "WrongProject"}, "project-own": {"reviewer", "default", ""}, "project-bare": {"reviewer", "", ""},
	} {
		o := example(t, "schedule-nightly.yaml")
		o.SetName(name)
		unstructured.RemoveNestedField(o.Object, "spec", "policyRef")
		_ = unstructured.SetNestedField(o.Object, c.agent, "spec", "agent")
		if c.project != "" {
			_ = unstructured.SetNestedField(o.Object, c.project, "spec", "project")
		}
		r.create(t, "schedules", o)
	}
	for _, name := range []string{"global-bare", "global-unknown", "project-other"} {
		r.ready(t, "schedules", name, notReady("WrongProject"))
	}
	for _, name := range []string{"global-ok", "global-self", "project-own", "project-bare"} {
		r.ready(t, "schedules", name, isReady)
	}
}

func TestAProjectThatAppearsLaterMakesTheScheduleReady(t *testing.T) {
	r := start(t)
	o := example(t, "schedule-nightly.yaml")
	o.SetName("late")
	unstructured.RemoveNestedField(o.Object, "spec", "policyRef")
	_ = unstructured.SetNestedField(o.Object, "dreamer", "spec", "agent")
	_ = unstructured.SetNestedField(o.Object, "blog", "spec", "project")
	r.create(t, "schedules", o)
	r.ready(t, "schedules", "late", notReady("WrongProject"))

	next := maps.Clone(*r.repos.Load())
	next["blog"] = config.ProjectRepositories{GitHub: []string{"blog-owner/blog"}}
	r.repos.Store(&next)
	r.ready(t, "schedules", "late", isReady)
}

func TestAProjectThatAppearsLaterMakesTheRepositoryReady(t *testing.T) {
	r := startWith(t, controllers.GateKinds(), func(d dynamic.Interface) dynamic.Interface { return d })
	r.secret(t, "github-read", map[string]any{"token": "x"})
	r.secret(t, "github-write", map[string]any{"token": "x"})
	o := example(t, "repository-app-a.yaml")
	_ = unstructured.SetNestedField(o.Object, "blog", "spec", "project")
	_ = unstructured.SetNestedStringSlice(o.Object, []string{"kagent/dreamer"}, "spec", "agents")
	unstructured.RemoveNestedField(o.Object, "spec", "gate")
	r.create(t, "repositories", o)
	r.ready(t, "repositories", o.GetName(), notReady("WrongProject"))

	next := maps.Clone(*r.repos.Load())
	next["blog"] = config.ProjectRepositories{GitHub: []string{"example-owner/app-a"}}
	r.repos.Store(&next)
	r.ready(t, "repositories", o.GetName(), isReady)
}

func TestAWebhookRuleOfAGlobalAgentNeedsAProject(t *testing.T) {
	r := start(t)
	for _, p := range []string{"reviewer-limits", "implementor-limits"} {
		o := example(t, "runpolicy-reviewer.yaml")
		o.SetName(p)
		r.create(t, "runpolicies", o)
	}
	r.secret(t, "github-webhook", goodSecret())
	h := example(t, "webhook-github.yaml")
	rules, _, _ := unstructured.NestedSlice(h.Object, "spec", "rules")
	rules[0].(map[string]any)["agent"] = "dreamer"
	_ = unstructured.SetNestedSlice(h.Object, rules, "spec", "rules")
	r.create(t, "webhooks", h)
	r.ready(t, "webhooks", "github", notReady("WrongProject"))
	got, err := r.dyn.Resource(gvr("webhooks")).Namespace(r.ns).Get(t.Context(), "github", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rules, _, _ = unstructured.NestedSlice(got.Object, "spec", "rules")
	rules[0].(map[string]any)["project"] = "default"
	_ = unstructured.SetNestedSlice(got.Object, rules, "spec", "rules")
	if _, err := r.dyn.Resource(gvr("webhooks")).Namespace(r.ns).Update(t.Context(), got, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	r.ready(t, "webhooks", "github", isReady)
}

func TestLookupServesAnEnabledValidHookWithItsSecretAndNothingElse(t *testing.T) {
	r := start(t)
	for _, p := range []string{"reviewer-limits", "implementor-limits"} {
		o := example(t, "runpolicy-reviewer.yaml")
		o.SetName(p)
		r.create(t, "runpolicies", o)
	}
	r.secret(t, "github-webhook", goodSecret())
	r.create(t, "webhooks", example(t, "webhook-github.yaml"))
	r.ready(t, "webhooks", "github", isReady)

	h, err := r.c.Lookup("github")
	if err != nil || string(h.Secret) != strings.Repeat("s", 40) || h.Webhook.Name != "github" || len(h.Webhook.Spec.Rules) == 0 {
		t.Fatalf("lookup: %v %+v", err, h.Webhook.Name)
	}
	if _, err := r.c.Lookup("nothere"); !errors.Is(err, webhook.ErrUnknownHook) {
		t.Fatal("an unknown name was served")
	}

	// A disabled hook is not served.
	hook, _ := r.dyn.Resource(gvr("webhooks")).Namespace(r.ns).Get(t.Context(), "github", metav1.GetOptions{})
	_ = unstructured.SetNestedField(hook.Object, false, "spec", "enabled")
	if _, err := r.dyn.Resource(gvr("webhooks")).Namespace(r.ns).Update(t.Context(), hook, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, err := r.c.Lookup("github"); return errors.Is(err, webhook.ErrUnknownHook) })

	// Deleted: gone.
	if err := r.dyn.Resource(gvr("webhooks")).Namespace(r.ns).Delete(t.Context(), "github", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, ok := r.c.Webhook("github"); return !ok })
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the condition never held")
}

func TestPolicyComesFromTheRunPoliciesOfTheAgentsThatUseThem(t *testing.T) {
	r := start(t)
	rev := example(t, "runpolicy-reviewer.yaml")
	impl := example(t, "runpolicy-implementor.yaml")
	def := example(t, "runpolicy-reviewer.yaml")
	def.SetName("default")
	_ = unstructured.SetNestedField(def.Object, "90s", "spec", "holdWindow")
	_ = unstructured.SetNestedField(def.Object, "7m", "spec", "holdMaxWait")
	_ = unstructured.SetNestedField(def.Object, "15m", "spec", "silentAfter")
	_ = unstructured.SetNestedField(def.Object, int64(5), "spec", "maxAttempts")
	for _, o := range []*unstructured.Unstructured{rev, impl, def} {
		r.create(t, "runpolicies", o)
	}
	r.create(t, "webhooks", example(t, "webhook-github.yaml"))
	sch := example(t, "schedule-nightly.yaml") // reviewer, reviewer-limits
	r.create(t, "schedules", sch)

	waitFor(t, func() bool { return len(r.c.Policy().AgentLimits) == 2 })
	p := r.c.Policy()
	if p.AgentLimits["kagent/reviewer"] != 3 {
		t.Errorf("agent limits: %v", p.AgentLimits)
	}
	if q := p.Quotas["kagent/reviewer"]; q.Max != 8 || q.Window != 24*time.Hour {
		t.Errorf("quotas: %v", p.Quotas)
	}
	if p.Hold.Quiet != 90*time.Second || p.Hold.Max != 7*time.Minute || p.Recovery.SilentAfter != 15*time.Minute || p.Recovery.MaxAttempts != 5 {
		t.Errorf("defaults from the policy named default: %+v", p)
	}
	var _ controllers.PolicySource = r.c
	if _, err := queue.New(nil, nil, p, queue.NoMask); err != nil {
		t.Errorf("queue refuses the policy: %v", err)
	}

	s := r.c.Settings("reviewer-limits")
	if s.Priority != 10 || s.Hold == nil || s.Hold.Quiet != 60*time.Second || s.Hold.Max != 5*time.Minute {
		t.Errorf("settings: %+v", s)
	}
	if s := r.c.Settings(""); s.Priority != 0 || s.Hold != nil {
		t.Errorf("no policy: %+v", s)
	}
}

func TestARunPolicySaysWhatTheQueueCannotDo(t *testing.T) {
	r := start(t)
	o := example(t, "runpolicy-reviewer.yaml")
	o.SetName("wide")
	_ = unstructured.SetNestedSlice(o.Object, []any{
		map[string]any{"scope": "Global", "max": int64(100), "per": "24h"},
		map[string]any{"scope": "Group", "max": int64(8), "per": "24h"},
	}, "spec", "quotas")
	_ = unstructured.SetNestedField(o.Object, int64(2), "spec", "concurrency", "perGroup")
	r.create(t, "runpolicies", o)
	r.ready(t, "runpolicies", "wide", isReady)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		got, _ := r.dyn.Resource(gvr("runpolicies")).Namespace(r.ns).Get(t.Context(), "wide", metav1.GetOptions{})
		list, _, _ := unstructured.NestedSlice(got.Object, "status", "conditions")
		for _, e := range list {
			m := e.(map[string]any)
			if m["type"] == "Applied" && m["status"] == "False" && strings.Contains(m["message"].(string), "perGroup") && strings.Contains(m["message"].(string), "Global") {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("no Applied=False condition that names what is not applied")
}

func TestARepositoryNeedsItsCredentials(t *testing.T) {
	r := startWith(t, controllers.GateKinds(), func(d dynamic.Interface) dynamic.Interface { return d })
	o := example(t, "repository-app-a.yaml")
	r.create(t, "repositories", o)
	r.ready(t, "repositories", o.GetName(), notReady("SecretNotFound"))
}

func TestARepositoryWithoutAReadCredentialIsReady(t *testing.T) {
	r := startWith(t, controllers.GateKinds(), func(d dynamic.Interface) dynamic.Interface { return d })
	r.secret(t, "github-write", map[string]any{"token": "t"})
	o := example(t, "repository-app-a.yaml")
	unstructured.RemoveNestedField(o.Object, "spec", "readCredentialRef")
	r.create(t, "repositories", o)
	r.ready(t, "repositories", o.GetName(), isReady)
}

func TestARepositoryWithoutAgentsSaysSo(t *testing.T) {
	r := startWith(t, controllers.GateKinds(), func(d dynamic.Interface) dynamic.Interface { return d })
	r.secret(t, "github-read", map[string]any{"token": "x"})
	r.secret(t, "github-write", map[string]any{"token": "x"})
	o := example(t, "repository-app-a.yaml")
	agents, _, _ := unstructured.NestedSlice(o.Object, "spec", "agents")
	unstructured.RemoveNestedField(o.Object, "spec", "agents")
	made := r.create(t, "repositories", o)
	if c := r.ready(t, "repositories", o.GetName(), notReady("NoAgents")); !strings.Contains(c.Message, "agents") {
		t.Errorf("message %q", c.Message)
	}
	made, err := r.dyn.Resource(gvr("repositories")).Namespace(r.ns).Get(t.Context(), made.GetName(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := unstructured.SetNestedSlice(made.Object, agents, "spec", "agents"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.dyn.Resource(gvr("repositories")).Namespace(r.ns).Update(t.Context(), made, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	r.ready(t, "repositories", o.GetName(), isReady)
}

// Two objects for one repository are two sets of rules: neither is in force, and both say so.
func TestTwoObjectsForOneRepository(t *testing.T) {
	r := startWith(t, controllers.GateKinds(), func(d dynamic.Interface) dynamic.Interface { return d })
	r.secret(t, "github-read", map[string]any{"token": "x"})
	r.secret(t, "github-write", map[string]any{"token": "x"})
	first := example(t, "repository-app-a.yaml")
	r.create(t, "repositories", first)
	r.ready(t, "repositories", first.GetName(), isReady)
	second := example(t, "repository-app-a.yaml")
	second.SetName("twin")
	if err := unstructured.SetNestedField(second.Object, "https://GitHub.com/Example-Owner/app-a.git", "spec", "url"); err != nil {
		t.Fatal(err)
	}
	r.create(t, "repositories", second)
	for name, other := range map[string]string{first.GetName(): "twin", "twin": first.GetName()} {
		if c := r.ready(t, "repositories", name, notReady("DuplicateURL")); !strings.Contains(c.Message, other) {
			t.Errorf("%s: message %q", name, c.Message)
		}
	}
	if err := r.dyn.Resource(gvr("repositories")).Namespace(r.ns).Delete(t.Context(), "twin", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	r.ready(t, "repositories", first.GetName(), isReady)
}

func TestASecretTheServiceMayNotReadIsReportedAsThatAndNotAsMissing(t *testing.T) {
	r := startWith(t, append(controllers.ServerKinds(), controllers.GateKinds()...), kubetest.DenySecrets)
	for _, p := range []string{"reviewer-limits", "implementor-limits"} {
		o := example(t, "runpolicy-reviewer.yaml")
		o.SetName(p)
		r.create(t, "runpolicies", o)
	}
	r.create(t, "webhooks", example(t, "webhook-github.yaml"))
	c := r.ready(t, "webhooks", "github", notReady("SecretNotReadable"))
	if !strings.Contains(c.Message, "github-webhook") || !strings.Contains(c.Message, "server.readableSecrets") {
		t.Fatalf("message: %q", c.Message)
	}
	o := example(t, "repository-app-a.yaml")
	r.create(t, "repositories", o)
	r.ready(t, "repositories", o.GetName(), notReady("SecretNotReadable"))
}

func TestTheServerSetNeverReadsASecretOfARepositoryNorWritesItsStatus(t *testing.T) {
	r := startWith(t, controllers.ServerKinds(), kubetest.DenySecrets)
	o := example(t, "repository-app-a.yaml")
	r.create(t, "repositories", o)
	p := example(t, "runpolicy-reviewer.yaml")
	p.SetName("control")
	r.create(t, "runpolicies", p)
	r.ready(t, "runpolicies", "control", isReady)
	time.Sleep(3 * time.Second)
	got, err := r.dyn.Resource(gvr("repositories")).Namespace(r.ns).Get(t.Context(), o.GetName(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, found, _ := unstructured.NestedMap(got.Object, "status"); found {
		t.Fatalf("the server wrote a Repository status: %v", got.Object["status"])
	}
}

func TestNotReadyWhileTheAPICannotBeReachedAndReadyAfterTheFirstSync(t *testing.T) {
	down, err := controllers.New(controllers.Options{Dyn: dynamic.NewForConfigOrDie(&rest.Config{Host: "http://127.0.0.1:1"}), Namespace: "ns", AgentNamespace: "kagent"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { _ = down.Run(ctx); close(done) }()
	time.Sleep(time.Second)
	if err := down.Ready(); err == nil || !strings.Contains(err.Error(), "webhooks") {
		t.Errorf("Ready with no API = %v", err)
	}
	cancel()
	<-done
	if err := start(t).c.Ready(); err != nil {
		t.Errorf("Ready after the first sync = %v", err)
	}
}
