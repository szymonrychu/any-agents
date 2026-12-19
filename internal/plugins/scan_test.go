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

func fakeGitHub(t *testing.T, dirs []string, sha string) *httptest.Server {
	t.Helper()
	files := map[string][]byte{
		"/raw/o/r/" + commit + "/.claude-plugin/plugin.json":     fixture(t, "plugin.json"),
		"/raw/o/r/" + commit + "/skills/alpha/SKILL.md":          fixture(t, "alpha.md"),
		"/raw/o/r/" + commit + "/skills/beta/SKILL.md":           fixture(t, "beta.md"),
		"/raw/o/r/" + commit + "/sub/.claude-plugin/plugin.json": fixture(t, "plugin.json"),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/o/r/commits/main":
			_, _ = fmt.Fprint(w, sha)
		case r.URL.Path == "/repos/o/r/git/trees/"+commit && r.URL.Query().Get("recursive") == "1":
			var entries []string
			for _, d := range dirs {
				entries = append(entries, fmt.Sprintf(`{"path":"skills/%s/SKILL.md","type":"blob"}`, d))
			}
			_, _ = fmt.Fprintf(w, `{"truncated":false,"tree":[%s]}`, strings.Join(entries, ","))
		case files[r.URL.Path] != nil:
			_, _ = w.Write(files[r.URL.Path])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func scanner(srv *httptest.Server) *Scanner {
	return &Scanner{BaseURL: srv.URL, RawURL: srv.URL + "/raw"}
}

func TestScanReadsThePluginAtTheResolvedCommit(t *testing.T) {
	srv := fakeGitHub(t, []string{"alpha", "beta"}, commit)
	got, err := scanner(srv).Scan(t.Context(), "https://github.com/o/r", "main", "")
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
	srv := fakeGitHub(t, nil, commit)
	got, err := scanner(srv).Scan(t.Context(), "https://github.com/o/r", "main", "sub")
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
	srv := fakeGitHub(t, dirs, commit)
	_, err := scanner(srv).Scan(t.Context(), "https://github.com/o/r", "main", "")
	if oe, ok := err.(*ops.Error); !ok || oe.Code != ops.CodeInvalid {
		t.Fatalf("err = %v, want invalid", err)
	}
}

func TestScanRefusesACommitThatIsNotHex(t *testing.T) {
	srv := fakeGitHub(t, nil, "../../etc/passwd")
	_, err := scanner(srv).Scan(t.Context(), "https://github.com/o/r", "main", "")
	if err == nil {
		t.Fatal("a resolved commit that is not 40 hex characters was accepted")
	}
}
