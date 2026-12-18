// Package gittest is a forge on this machine, real bare repositories behind git http-backend, and
// working copies for tests and the development service.
package gittest

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
)

type Forge struct {
	URL, CA, Read, Write string

	t    testing.TB
	root string
	mu   sync.Mutex
	lfs  map[string]bool
}

// LFS makes the forge know a Git LFS object, as if somebody had pushed it, and returns its pointer file.
func (f *Forge) LFS(content []byte) string {
	sum := sha256.Sum256(content)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lfs == nil {
		f.lfs = map[string]bool{}
	}
	f.lfs[hex.EncodeToString(sum[:])] = true
	return fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%x\nsize %d\n", sum, len(content))
}

// batch answers the download batch request of Git LFS: a download action for the objects it knows.
func (f *Forge) batch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Objects []struct {
			OID  string `json:"oid"`
			Size int64  `json:"size"`
		} `json:"objects"`
	}
	if _, token, _ := r.BasicAuth(); token != f.Write && token != f.Read || json.NewDecoder(r.Body).Decode(&in) != nil {
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}
	type object struct {
		OID     string         `json:"oid"`
		Size    int64          `json:"size"`
		Actions map[string]any `json:"actions,omitempty"`
		Error   map[string]any `json:"error,omitempty"`
	}
	var out []object
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, o := range in.Objects {
		obj := object{OID: o.OID, Size: o.Size, Actions: map[string]any{"download": map[string]string{"href": f.URL + "/_lfs/" + o.OID}}}
		if !f.lfs[o.OID] {
			obj.Actions, obj.Error = nil, map[string]any{"code": 404, "message": "not found"}
		}
		out = append(out, obj)
	}
	w.Header().Set("Content-Type", "application/vnd.git-lfs+json")
	_ = json.NewEncoder(w).Encode(map[string]any{"transfer": "basic", "objects": out})
}

func New(t testing.TB) *Forge {
	t.Helper()
	f := &Forge{t: t, root: t.TempDir(), Read: "read-" + rand.Text(), Write: "write-" + rand.Text()}
	srv := httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	f.URL, f.CA = srv.URL, filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(f.CA, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *Forge) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, ".git/info/lfs/objects/batch") {
		f.batch(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v3/repos/") { // no branch is protected
		if auth := r.Header.Get("Authorization"); auth != "Bearer "+f.Read && auth != "Bearer "+f.Write {
			http.Error(w, "no", http.StatusUnauthorized)
		} else if strings.Contains(r.URL.Path, "/rules/branches/") {
			_, _ = w.Write([]byte("[]"))
		} else {
			_, _ = w.Write([]byte(`{"protected": false}`))
		}
		return
	}
	push := strings.HasSuffix(r.URL.Path, "/git-receive-pack") || r.URL.Query().Get("service") == "git-receive-pack"
	if _, token, _ := r.BasicAuth(); token != f.Write && (token != f.Read || push) {
		w.Header().Set("WWW-Authenticate", `Basic realm="forge"`)
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}
	git, err := exec.LookPath("git")
	body, readErr := io.ReadAll(r.Body) // CGI wants a length
	if err != nil || readErr != nil {
		http.Error(w, "broken", http.StatusInternalServerError)
		return
	}
	r.URL.Path = strings.Replace(r.URL.Path, ".git/", "/", 1)
	r.Body, r.ContentLength, r.TransferEncoding = io.NopCloser(bytes.NewReader(body)), int64(len(body)), nil
	(&cgi.Handler{Path: git, Args: []string{"http-backend"}, Env: []string{"GIT_PROJECT_ROOT=" + f.root, "GIT_HTTP_EXPORT_ALL=1",
		"GIT_CONFIG_NOSYSTEM=1", "HOME=" + f.root, "GIT_PROTOCOL=" + r.Header.Get("Git-Protocol")}}).ServeHTTP(w, r)
}

func (f *Forge) Create(name string, files map[string]string) {
	f.t.Helper()
	dir := filepath.Join(f.root, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		f.t.Fatal(err)
	}
	f.Git(name, "init", "-q", "--bare", "-b", "main")
	f.Git(name, "config", "http.receivepack", "true")
	w := NewWork(f.t)
	w.OK("init", "-q", "-b", "main")
	w.Commit("Start", files)
	w.OK("push", "-q", dir, "main")
}

// Dir is the bare repository on disk, for a working copy that pushes to it directly.
func (f *Forge) Dir(name string) string { return filepath.Join(f.root, name) }

func (f *Forge) Git(name string, args ...string) string {
	f.t.Helper()
	return (&Work{t: f.t, dir: filepath.Join(f.root, name), env: gitEnv(f.root)}).OK(args...)
}

func (f *Forge) Has(name, sha string) bool {
	_, err := (&Work{t: f.t, dir: filepath.Join(f.root, name), env: gitEnv(f.root)}).Git("cat-file", "-e", sha)
	return err == nil
}

type Work struct {
	t   testing.TB
	dir string
	env []string
}

// NewWork is an empty folder in which git runs with these pairs of config keys and values.
func NewWork(t testing.TB, config ...string) *Work {
	t.Helper()
	w := &Work{t: t, dir: t.TempDir(), env: gitEnv(t.TempDir())}
	for i := 0; i < len(config); i += 2 {
		w.OK("config", "--global", "--add", config[i], config[i+1])
	}
	return w
}

func gitEnv(home string) []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C",
		"GIT_AUTHOR_NAME=Robot", "GIT_AUTHOR_EMAIL=robot@example.com", "GIT_COMMITTER_NAME=Robot", "GIT_COMMITTER_EMAIL=robot@example.com"}
}

func (w *Work) Git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = w.dir, w.env
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (w *Work) OK(args ...string) string {
	w.t.Helper()
	out, err := w.Git(args...)
	if err != nil {
		w.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func (w *Work) Commit(message string, files map[string]string) string {
	w.t.Helper()
	for name, body := range files {
		p := filepath.Join(w.dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			w.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			w.t.Fatal(err)
		}
	}
	w.OK("add", "-A")
	w.OK("commit", "-q", "-m", message)
	return w.OK("rev-parse", "HEAD")
}

// WriteExecutable writes a script that the test runs soon after. No fork may start between open and
// close, or its child keeps the write descriptor and exec fails with "text file busy" (golang/go#22315).
func WriteExecutable(t testing.TB, path, content string) {
	t.Helper()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(content)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
}
