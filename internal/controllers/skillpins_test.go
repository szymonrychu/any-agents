package controllers_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/upstream"
)

const pinPrefix = "harbor.example.com/skills"

func digest(c byte) string { return "sha256:" + strings.Repeat(string(c), 64) }

func ociRef(name string, c byte) string { return pinPrefix + "/default/" + name + "@" + digest(c) }

func bundleRef(cat string, c byte) string {
	return pinPrefix + "/default/categories/" + cat + "@" + digest(c)
}

type pin struct{ ref, path string }

func bundled(name, ref string) map[string]any {
	return map[string]any{"name": name, "source": map[string]any{"oci": ref, "path": name}}
}

func kagentGVR(plural string) schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: "api.kagent.dev", Version: "v1alpha3", Resource: plural}
}

func oci(name, ref string) map[string]any {
	return map[string]any{"name": name, "source": map[string]any{"oci": ref}}
}

func gitEntry(name string) map[string]any {
	return map[string]any{"name": name, "source": map[string]any{"git": map[string]any{"url": "https://github.com/o/r", "commit": strings.Repeat("a", 40)}, "path": "skills/" + name}}
}

func anySkills(t *testing.T, tenants map[string]map[string]pin) *httptest.Server {
	t.Helper()
	return anySkillsNeeding(t, tenants, nil)
}

func anySkillsNeeding(t *testing.T, tenants map[string]map[string]pin, needs map[string][]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no token", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/tenants":
			names := []string{}
			for n := range tenants {
				names = append(names, n)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tenants": names, "default": "default"})
		case "/api/v1/skills":
			out := []map[string]any{}
			for name, p := range tenants[r.Header.Get("X-Any-Skills-Tenant")] {
				out = append(out, map[string]any{"name": name, "artifact": p.ref, "artifact_path": p.path})
			}
			_ = json.NewEncoder(w).Encode(out)
		case "/api/v1/closure":
			tenant := r.Header.Get("X-Any-Skills-Tenant")
			var members []map[string]any
			for _, name := range r.URL.Query()["skill"] {
				for _, n := range append(append([]string{}, needs[name]...), name) {
					p := tenants[tenant][n]
					members = append(members, map[string]any{"name": n, "artifact": p.ref, "artifact_path": p.path})
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"skills": members})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type bearer struct{}

func (bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer tok")
	return http.DefaultTransport.RoundTrip(r)
}

func skillsOf(t *testing.T, dyn dynamic.Interface, ns, plural, name string, path ...string) []any {
	t.Helper()
	o, err := dyn.Resource(kagentGVR(plural)).Namespace(ns).Get(t.Context(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got, _, _ := unstructured.NestedSlice(o.Object, path...)
	return got
}

func TestSkillPins(t *testing.T) {
	dyn := dynamic.NewForConfigOrDie(kubetest.Config(t))
	ns := kubetest.Namespace(t)
	mk := func(plural, kind, name string, spec map[string]any) {
		o := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": kind, "metadata": map[string]any{"name": name}, "spec": spec}}
		if _, err := dyn.Resource(kagentGVR(plural)).Namespace(ns).Create(t.Context(), o, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	list := func(e ...map[string]any) []any {
		out := make([]any, len(e))
		for i := range e {
			out[i] = e[i]
		}
		return out
	}
	mk("agenttemplates", "AgentTemplate", "migrate", map[string]any{"skills": list(oci("review", ociRef("review", 'a')))})
	mk("agenttemplates", "AgentTemplate", "moved", map[string]any{"skills": list(bundled("review", bundleRef("eng", 'a')))})
	mk("agenttemplates", "AgentTemplate", "current", map[string]any{"skills": list(bundled("review", bundleRef("eng", 'b')))})
	mk("agenttemplates", "AgentTemplate", "gone", map[string]any{"skills": list(bundled("review", bundleRef("eng", 'a')), bundled("deleted", bundleRef("eng", 'a')))})
	mk("agenttemplates", "AgentTemplate", "foreign", map[string]any{"skills": list(oci("x", "harbor.example.com/other/x@"+digest('a')), gitEntry("g"))})
	mk("agenttemplates", "AgentTemplate", "unexported", map[string]any{"skills": list(oci("fresh", ociRef("fresh", 'a')))})
	mk("agents", "Agent", "inline", map[string]any{"harnessRef": map[string]any{"name": "h"}, "template": map[string]any{"inline": map[string]any{"skills": list(bundled("review", bundleRef("eng", 'a')))}}})
	mk("agenttemplates", "AgentTemplate", "badref", map[string]any{"skills": list(oci("evil", ociRef("evil", 'a')))})
	mk("agenttemplates", "AgentTemplate", "badpath", map[string]any{"skills": list(oci("slash", ociRef("slash", 'a')), oci("dots", ociRef("dots", 'a')))})
	mk("agenttemplates", "AgentTemplate", "hidden", map[string]any{"skills": list(oci("secret", pinPrefix+"/other/secret@"+digest('a')))})
	srv := anySkills(t, map[string]map[string]pin{"default": {
		"review": {bundleRef("eng", 'b'), "review"},
		"fresh":  {"", ""},
		"evil":   {"evil.example.com/x@" + digest('c'), "evil"},
		"slash":  {bundleRef("eng", 'b'), "a/b"},
		"dots":   {bundleRef("eng", 'b'), ".."},
	}})
	reader := upstream.SkillsReader{URL: srv.URL, Prefix: pinPrefix, HTTP: &http.Client{Transport: bearer{}}}
	pins := controllers.NewSkillPins(controllers.SkillPinsOptions{Dyn: dyn, Namespace: ns, Prefix: pinPrefix, Current: reader.Current})

	rv := func(name string) string {
		o, err := dyn.Resource(kagentGVR("agenttemplates")).Namespace(ns).Get(t.Context(), name, metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return o.GetResourceVersion()
	}
	before := rv("current")
	if err := pins.Pass(t.Context()); err != nil {
		t.Fatal(err)
	}

	want := func(what string, got []any, w ...map[string]any) {
		t.Helper()
		g, _ := json.Marshal(got)
		e, _ := json.Marshal(list(w...))
		if string(g) != string(e) {
			t.Errorf("%s: skills = %s, want %s", what, g, e)
		}
	}
	tmpl := func(name string) []any { return skillsOf(t, dyn, ns, "agenttemplates", name, "spec", "skills") }
	want("per-skill entry migrates", tmpl("migrate"), bundled("review", bundleRef("eng", 'b')))
	want("bundle digest moves", tmpl("moved"), bundled("review", bundleRef("eng", 'b')))
	want("inline agent", skillsOf(t, dyn, ns, "agents", "inline", "spec", "template", "inline", "skills"), bundled("review", bundleRef("eng", 'b')))
	want("gone skill", tmpl("gone"), bundled("review", bundleRef("eng", 'b')))
	want("foreign and git", tmpl("foreign"), oci("x", "harbor.example.com/other/x@"+digest('a')), gitEntry("g"))
	want("not exported yet", tmpl("unexported"), oci("fresh", ociRef("fresh", 'a')))
	want("artifact outside the repository", tmpl("badref"), oci("evil", ociRef("evil", 'a')))
	want("path that is not one directory", tmpl("badpath"), oci("slash", ociRef("slash", 'a')), oci("dots", ociRef("dots", 'a')))
	want("tenant the follower cannot see", tmpl("hidden"), oci("secret", pinPrefix+"/other/secret@"+digest('a')))
	if rv("current") != before {
		t.Error("a template that was already current was written")
	}

	mk("agenttemplates", "AgentTemplate", "stale", map[string]any{"skills": list(bundled("deleted", bundleRef("eng", 'a')))})
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	broken := controllers.NewSkillPins(controllers.SkillPinsOptions{Dyn: dyn, Namespace: ns, Prefix: pinPrefix,
		Current: upstream.SkillsReader{URL: down.URL, Prefix: pinPrefix, HTTP: &http.Client{}}.Current})
	if err := broken.Pass(t.Context()); err == nil {
		t.Error("a failed read did not fail the pass")
	}
	want("failed read removes nothing", tmpl("stale"), bundled("deleted", bundleRef("eng", 'a')))
}

func TestSkillPinsDropAPinOfAnotherProject(t *testing.T) {
	dyn := dynamic.NewForConfigOrDie(kubetest.Config(t))
	ns := kubetest.Namespace(t)
	foreign := func(project, name string) map[string]any {
		return bundled(name, pinPrefix+"/"+project+"/categories/eng@"+digest('a'))
	}
	mk := func(plural, kind, name string, skills ...map[string]any) {
		list := make([]any, len(skills))
		for i := range skills {
			list[i] = skills[i]
		}
		spec := map[string]any{"skills": list}
		if plural == "agents" {
			spec = map[string]any{"harnessRef": map[string]any{"name": "h"}, "template": map[string]any{"inline": spec}}
		}
		o := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": kind, "metadata": map[string]any{"name": name}, "spec": spec}}
		if _, err := dyn.Resource(kagentGVR(plural)).Namespace(ns).Create(t.Context(), o, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	mk("agents", "Agent", "of-a", foreign("a", "mine"), foreign("b", "theirs"), foreign("default", "shared"))
	mk("agenttemplates", "AgentTemplate", "both", foreign("a", "mine"), foreign("default", "shared"))
	users := map[string][]string{"agents/" + ns + "/of-a": {"a"}, "agenttemplates/" + ns + "/both": {"a", "b"}}
	tenants := map[string]map[string]pin{}
	for _, p := range []string{"a", "b", "default"} {
		tenants[p] = map[string]pin{}
		for _, n := range []string{"mine", "theirs", "shared"} {
			tenants[p][n] = pin{pinPrefix + "/" + p + "/categories/eng@" + digest('a'), n}
		}
	}
	srv := anySkills(t, tenants)
	reader := upstream.SkillsReader{URL: srv.URL, Prefix: pinPrefix, HTTP: &http.Client{Transport: bearer{}}}
	pins := controllers.NewSkillPins(controllers.SkillPinsOptions{Dyn: dyn, Namespace: ns, Prefix: pinPrefix, Current: reader.Current,
		Users: func(plural, key string) []string { return users[plural+"/"+key] }})
	if err := pins.Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	names := func(plural, name string, path ...string) []string {
		var out []string
		for _, e := range skillsOf(t, dyn, ns, plural, name, path...) {
			out = append(out, e.(map[string]any)["name"].(string))
		}
		return out
	}
	if got := names("agents", "of-a", "spec", "template", "inline", "skills"); strings.Join(got, ",") != "mine,shared" {
		t.Errorf("agent of a keeps %v", got)
	}
	if got := names("agenttemplates", "both", "spec", "skills"); strings.Join(got, ",") != "shared" {
		t.Errorf("template of a and b keeps %v", got)
	}
}

func TestSkillPinsAddWhatAPinnedSkillNowNeeds(t *testing.T) {
	dyn := dynamic.NewForConfigOrDie(kubetest.Config(t))
	ns := kubetest.Namespace(t)
	mk := func(name string, skills ...map[string]any) {
		list := make([]any, len(skills))
		for i := range skills {
			list[i] = skills[i]
		}
		o := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": "AgentTemplate", "metadata": map[string]any{"name": name}, "spec": map[string]any{"skills": list}}}
		if _, err := dyn.Resource(kagentGVR("agenttemplates")).Namespace(ns).Create(t.Context(), o, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	tenant := map[string]pin{"a": {bundleRef("eng", 'a'), "a"}, "d": {bundleRef("eng", 'a'), "d"}}
	var full []map[string]any
	for i := range 49 {
		n := fmt.Sprintf("f%d", i)
		tenant[n] = pin{bundleRef("eng", 'a'), n}
		full = append(full, bundled(n, bundleRef("eng", 'a')))
	}
	mk("short", bundled("a", bundleRef("eng", 'a')))
	mk("full", append(full, bundled("a", bundleRef("eng", 'a')))...)
	srv := anySkillsNeeding(t, map[string]map[string]pin{"default": tenant}, map[string][]string{"a": {"d"}})
	reader := upstream.SkillsReader{URL: srv.URL, Prefix: pinPrefix, HTTP: &http.Client{Transport: bearer{}}}
	var logs strings.Builder
	pins := controllers.NewSkillPins(controllers.SkillPinsOptions{Dyn: dyn, Namespace: ns, Prefix: pinPrefix, Current: reader.Current, Closure: reader.Closure,
		Log: slog.New(slog.NewTextHandler(&logs, nil))})
	if err := pins.Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range skillsOf(t, dyn, ns, "agenttemplates", "short", "spec", "skills") {
		got = append(got, e.(map[string]any)["name"].(string))
	}
	if strings.Join(got, ",") != "a,d" {
		t.Errorf("short template has %v", got)
	}
	if n := len(skillsOf(t, dyn, ns, "agenttemplates", "full", "spec", "skills")); n != 50 {
		t.Errorf("full template has %d entries", n)
	}
	if !strings.Contains(logs.String(), "50") {
		t.Errorf("the refusal was not logged: %s", logs.String())
	}
}
