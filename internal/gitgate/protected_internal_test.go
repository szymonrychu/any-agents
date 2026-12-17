package gitgate

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
)

func askForge(t *testing.T, forge v1alpha1.Provider, answers map[string]string) (*Gate, *target, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.EscapedPath())
		mu.Unlock()
		for _, suffix := range slices.SortedFunc(maps.Keys(answers), func(a, b string) int { return len(b) - len(a) }) {
			if body := answers[suffix]; strings.HasSuffix(r.URL.EscapedPath(), suffix) {
				if body == "" {
					http.Error(w, "no", http.StatusInternalServerError)
					return
				}
				_, _ = w.Write([]byte(body))
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	g := &Gate{api: srv.Client()}
	tg := &target{object: v1alpha1.Repository{Spec: v1alpha1.RepositorySpec{Forge: forge}}, url: srv.URL + "/o/n", name: "o/n"}
	return g, tg, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

func TestProtected_AskedAboutExactlyTheBranch(t *testing.T) {
	g, tg, seen := askForge(t, v1alpha1.ProviderGitHub, map[string]string{"/branches/rel%231": `{"protected": false}`, "/rules/branches/rel%231": `[]`,
		"/branches/a/b": `{"protected": false}`, "/rules/branches/a/b": `[]`})
	for _, ref := range []string{"refs/heads/rel#1", "refs/heads/a/b"} {
		if prot, err := g.protected(t.Context(), tg, ref); err != nil || prot {
			t.Fatalf("%s: %v %v", ref, prot, err)
		}
	}
	got := strings.Join(seen(), " ")
	for _, want := range []string{"/branches/rel%231", "/branches/a/b"} {
		if !strings.Contains(got, want) {
			t.Errorf("no request for %s in %s", want, got)
		}
	}
	g, tg, seen = askForge(t, v1alpha1.ProviderGitLab, map[string]string{"/branches/a%2Fb": `{"protected": false}`})
	if prot, err := g.protected(t.Context(), tg, "refs/heads/a/b"); err != nil || prot {
		t.Fatalf("gitlab: %v %v", prot, err)
	}
	if got := seen(); len(got) != 1 || !strings.HasSuffix(got[0], "/branches/a%2Fb") {
		t.Errorf("gitlab asked %v", got)
	}
}

func TestProtected_ARulesetThatForbidsRewritesProtects(t *testing.T) {
	branch := `{"protected": false}`
	for name, c := range map[string]struct {
		rules      string
		want, fail bool
	}{
		"non_fast_forward": {rules: `[{"type": "deletion"}, {"type": "non_fast_forward"}]`, want: true},
		"other rules":      {rules: `[{"type": "deletion"}]`},
		"no answer":        {rules: "", fail: true},
		"bad answer":       {rules: `{}`, fail: true},
	} {
		g, tg, _ := askForge(t, v1alpha1.ProviderGitHub, map[string]string{"/branches/x": branch, "/rules/branches/x": c.rules})
		prot, err := g.protected(t.Context(), tg, "refs/heads/x")
		if (err != nil) != c.fail || prot != c.want {
			t.Errorf("%s: protected %v, error %v", name, prot, err)
		}
	}
}

func TestProtected_GitLabWithoutTheFieldIsAnError(t *testing.T) {
	g, tg, _ := askForge(t, v1alpha1.ProviderGitLab, map[string]string{"/branches/x": `{"name": "x"}`})
	if prot, err := g.protected(t.Context(), tg, "refs/heads/x"); err == nil || prot {
		t.Fatalf("protected %v, error %v", prot, err)
	}
}
