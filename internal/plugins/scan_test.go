package plugins

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/internal/ops"
)

const commit = "0123456789abcdef0123456789abcdef01234567"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fakeGitHub(t *testing.T, dirs []string) *httptest.Server {
	t.Helper()
	files := map[string][]byte{
		"/repos/o/r/contents/.claude-plugin/plugin.json":     fixture(t, "plugin.json"),
		"/repos/o/r/contents/skills/alpha/SKILL.md":          fixture(t, "alpha.md"),
		"/repos/o/r/contents/skills/beta/SKILL.md":           fixture(t, "beta.md"),
		"/repos/o/r/contents/sub/.claude-plugin/plugin.json": fixture(t, "plugin.json"),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/o/r/commits/main":
			_, _ = fmt.Fprint(w, commit)
		case r.URL.Path == "/repos/o/r/contents/skills" && r.URL.Query().Get("ref") == commit:
			var entries []string
			for _, d := range dirs {
				entries = append(entries, fmt.Sprintf(`{"name":%q,"type":"dir"}`, d))
			}
			_, _ = fmt.Fprintf(w, "[%s]", strings.Join(entries, ","))
		case files[r.URL.Path] != nil && r.URL.Query().Get("ref") == commit:
			_, _ = w.Write(files[r.URL.Path])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestScanReadsThePluginAtTheResolvedCommit(t *testing.T) {
	srv := fakeGitHub(t, []string{"alpha", "beta"})
	got, err := (&Scanner{BaseURL: srv.URL}).Scan(t.Context(), "https://github.com/o/r", "main", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Commit != commit || got.Name != "lab-tools" || got.Description != "Tools of the lab" || got.Repo != "https://github.com/o/r" {
		t.Fatalf("scan = %+v", got)
	}
	if want := []string{"alpha", "beta-skill"}; !slices.Equal(got.Skills, want) {
		t.Fatalf("skills = %v, want %v", got.Skills, want)
	}
}

func TestScanReadsAPluginInASubdirectory(t *testing.T) {
	srv := fakeGitHub(t, nil)
	got, err := (&Scanner{BaseURL: srv.URL}).Scan(t.Context(), "https://github.com/o/r", "main", "sub")
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "sub" || got.Name != "lab-tools" || len(got.Skills) != 0 {
		t.Fatalf("scan = %+v", got)
	}
}

func TestScanRefusesMoreThanFiftySkills(t *testing.T) {
	var dirs []string
	for i := range 51 {
		dirs = append(dirs, fmt.Sprintf("s%d", i))
	}
	srv := fakeGitHub(t, dirs)
	_, err := (&Scanner{BaseURL: srv.URL}).Scan(t.Context(), "https://github.com/o/r", "main", "")
	if oe, ok := err.(*ops.Error); !ok || oe.Code != ops.CodeInvalid {
		t.Fatalf("err = %v, want invalid", err)
	}
}
