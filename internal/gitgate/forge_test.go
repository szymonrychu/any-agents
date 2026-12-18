package gitgate_test

import (
	"bytes"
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
	"testing"
)

// forge is a git host: real bare repositories behind git http-backend on https,
// with one token that may only read and one that may push.
type forge struct {
	t        *testing.T
	root, ca string
	srv      *httptest.Server
	read     string
	write    string

	mu sync.Mutex
	// pushes counts the POSTs of receive-pack that the forge got.
	pushes int
	// down makes every request fail.
	down bool
	// public lets anyone read; pushing still needs the write token.
	public bool
	// requests and auths count the requests and those that carried an Authorization header.
	requests, auths int
	// failDiscovery and failPost make the push requests fail: the one that asks for
	// the refs, or the one that carries the commits.
	failDiscovery, failPost bool
	// failNext is how many requests fail before they work again.
	failNext int
	// every runs before each request, outside the lock.
	every func()
	// beforeRefs runs before a push gets to see the refs, before runs before its
	// commits are taken; both outside the lock.
	beforeRefs, before func()
	// protected names the branches that the API reports as protected.
	protected map[string]bool

	// lfs holds the objects by repository and oid; storage is where the links of the
	// batch answer point, the forge itself unless a test says otherwise.
	lfs     map[string]map[string][]byte
	storage string
	// lfsFailPut makes the storage refuse uploads with 500, lfsPuts counts the ones it took.
	lfsFailPut bool
	lfsPuts    int
	// lfsUploadError makes the batch API refuse every upload with this message.
	lfsUploadError string
}

const storageSig = "storage-signature-" + "0123456789abcdef"

func newForge(t *testing.T) *forge {
	t.Helper()
	f := &forge{t: t, root: t.TempDir(), read: "canary-read-" + strings.Repeat("r", 24), write: "canary-write-" + strings.Repeat("w", 24), lfs: map[string]map[string][]byte{}}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	f.storage = f.srv.URL
	f.ca = filepath.Join(t.TempDir(), "ca.pem")
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.srv.Certificate().Raw})
	if err := os.WriteFile(f.ca, cert, 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *forge) serve(w http.ResponseWriter, r *http.Request) {
	if f.serveLFS(w, r) {
		return
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, "/api/v3/repos/"); ok {
		f.api(w, r, rest)
		return
	}
	push := strings.HasSuffix(r.URL.Path, "/git-receive-pack") || r.URL.Query().Get("service") == "git-receive-pack"
	_, token, _ := r.BasicAuth()
	f.mu.Lock()
	f.requests++
	if r.Header.Get("Authorization") != "" {
		f.auths++
	}
	public := f.public
	f.mu.Unlock()
	if token != f.write && (token != f.read || push) && (push || !public) {
		w.Header().Set("WWW-Authenticate", `Basic realm="forge"`)
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}
	f.mu.Lock()
	down, before, every := f.down, f.before, f.every
	if f.failNext > 0 {
		f.failNext--
		down = true
	}
	if push && (r.Method == http.MethodPost && f.failPost || r.Method != http.MethodPost && f.failDiscovery) {
		down = true
	}
	if r.Method == http.MethodPost && push {
		f.pushes++
	} else if before = nil; push {
		before = f.beforeRefs
	}
	f.mu.Unlock()
	if every != nil {
		every()
	}
	if down {
		http.Error(w, "down", http.StatusBadGateway)
		return
	}
	if before != nil {
		before()
	}
	r.URL.Path = strings.Replace(r.URL.Path, ".git/", "/", 1)
	body, _ := io.ReadAll(r.Body) // CGI wants a length
	r.Body, r.ContentLength, r.TransferEncoding = io.NopCloser(bytes.NewReader(body)), int64(len(body)), nil
	git, _ := exec.LookPath("git")
	(&cgi.Handler{Path: git, Args: []string{"http-backend"}, Env: []string{
		"GIT_PROJECT_ROOT=" + f.root, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_NOSYSTEM=1", "HOME=" + f.root,
		"GIT_PROTOCOL=" + r.Header.Get("Git-Protocol"),
	}}).ServeHTTP(w, r)
}

// api answers what GitHub answers for a branch: whether it is protected.
func (f *forge) api(w http.ResponseWriter, r *http.Request, rest string) {
	if auth := r.Header.Get("Authorization"); auth != "Bearer "+f.read && auth != "Bearer "+f.write {
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}
	if name, branch, ok := strings.Cut(rest, "/rules/branches/"); ok && name == app && branch != "" {
		_, _ = w.Write([]byte(`[{"type": "deletion"}]`))
		return
	}
	name, branch, _ := strings.Cut(rest, "/branches/")
	f.mu.Lock()
	protected := f.protected["refs/heads/"+branch]
	f.mu.Unlock()
	if name != app || branch == "" {
		http.NotFound(w, r)
		return
	}
	_, _ = fmt.Fprintf(w, `{"name": %q, "protected": %t}`, branch, protected)
}

func (f *forge) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *forge) seen() (requests, auths int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests, f.auths
}

func (f *forge) pushCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pushes
}

func (f *forge) url(name string) string { return f.srv.URL + "/" + name }

// git runs git in a repository of the forge.
func (f *forge) git(name string, args ...string) string {
	f.t.Helper()
	out, err := f.try(name, args...)
	if err != nil {
		f.t.Fatalf("forge: git %v: %v\n%s", args, err, out)
	}
	return out
}

func (f *forge) try(name string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", filepath.Join(f.root, name)}, args...)...)
	cmd.Env = cleanEnv(f.root)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// create makes a bare repository with one commit on main and returns a working
// copy that pushes to the forge directly, as a person would.
func (f *forge) create(name string) *work {
	f.t.Helper()
	dir := filepath.Join(f.root, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		f.t.Fatal(err)
	}
	f.git(name, "init", "-q", "--bare", "-b", "main")
	f.git(name, "config", "http.receivepack", "true")
	w := &work{t: f.t, dir: f.t.TempDir(), env: cleanEnv(f.t.TempDir())}
	w.ok("init", "-q", "-b", "main")
	w.ok("remote", "add", "origin", dir)
	w.commit("first", map[string]string{"README.md": "# app\n"})
	w.ok("push", "-q", "origin", "main")
	return w
}

// has reports whether the forge has the object at all, reachable or not.
func (f *forge) has(name, sha string) bool {
	_, err := f.try(name, "cat-file", "-e", sha)
	return err == nil
}

func (f *forge) ref(name, ref string) string {
	out, err := f.try(name, "rev-parse", "--verify", "-q", ref)
	if err != nil {
		return ""
	}
	return out
}

// refs are all refs of a repository, to compare before and after.
func (f *forge) refs(name string) string { return f.git(name, "for-each-ref") }

func cleanEnv(home string) []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C",
		"GIT_AUTHOR_NAME=Robot", "GIT_AUTHOR_EMAIL=robot@example.com", "GIT_COMMITTER_NAME=Robot", "GIT_COMMITTER_EMAIL=robot@example.com"}
}

// work is a working copy driven by the real git client.
type work struct {
	t   *testing.T
	dir string
	env []string
}

func (w *work) git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = w.dir, w.env
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// pipe runs git with an input.
func (w *work) pipe(in string, args ...string) string {
	w.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env, cmd.Stdin = w.dir, w.env, strings.NewReader(in)
	out, err := cmd.Output()
	if err != nil {
		w.t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func (w *work) ok(args ...string) string {
	w.t.Helper()
	out, err := w.git(args...)
	if err != nil {
		w.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func (w *work) write(files map[string]string) {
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
}

// commit writes the files, commits everything and returns the commit id.
func (w *work) commit(message string, files map[string]string) string {
	w.t.Helper()
	w.write(files)
	w.ok("add", "-A")
	w.ok("commit", "-q", "--allow-empty", "-m", message)
	return w.ok("rev-parse", "HEAD")
}

// lfsPut stores an object at the forge and returns its oid.
func (f *forge) lfsPut(repo string, content []byte) string {
	sum := sha256.Sum256(content)
	oid := hex.EncodeToString(sum[:])
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lfs[repo] == nil {
		f.lfs[repo] = map[string][]byte{}
	}
	f.lfs[repo][oid] = content
	return oid
}

func (f *forge) lfsGet(repo, oid string) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.lfs[repo][oid]
	return b, ok
}

func (f *forge) lfsCount(repo string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.lfs[repo])
}

// pointerOf is the pointer file of an object.
func pointerOf(content []byte) string {
	sum := sha256.Sum256(content)
	return fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%x\nsize %d\n", sum, len(content))
}

// serveLFS is the LFS server of the forge: the batch API at <repo>.git/info/lfs and the storage under /_lfs.
func (f *forge) serveLFS(w http.ResponseWriter, r *http.Request) bool {
	_, token, _ := r.BasicAuth()
	if rest, ok := strings.CutPrefix(r.URL.Path, "/_lfs/"); ok {
		i := strings.LastIndex(rest, "/")
		repo, oid := rest[:i], rest[i+1:]
		if r.Header.Get("X-Storage-Sig") != storageSig {
			http.Error(w, "no signature", http.StatusForbidden)
			return true
		}
		switch r.Method {
		case http.MethodGet:
			b, ok := f.lfsGet(repo, oid)
			if !ok {
				http.NotFound(w, r)
				return true
			}
			_, _ = w.Write(b)
		case http.MethodPut:
			f.mu.Lock()
			fail := f.lfsFailPut
			f.mu.Unlock()
			if fail {
				http.Error(w, "storage is down", http.StatusInternalServerError)
				return true
			}
			body, _ := io.ReadAll(r.Body)
			if got := f.lfsPut(repo, body); got != oid {
				http.Error(w, "wrong oid", http.StatusUnprocessableEntity)
				return true
			}
			f.mu.Lock()
			f.lfsPuts++
			f.mu.Unlock()
		}
		return true
	}
	repo, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".git/info/lfs/objects/batch")
	if !ok {
		return false
	}
	var in struct {
		Operation string `json:"operation"`
		Objects   []struct {
			OID  string `json:"oid"`
			Size int64  `json:"size"`
		} `json:"objects"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&in) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return true
	}
	if token != f.write && (token != f.read || in.Operation != "download") && (!f.public || in.Operation != "download") {
		w.Header().Set("LFS-Authenticate", `Basic realm="forge"`)
		http.Error(w, `{"message":"no"}`, http.StatusUnauthorized)
		return true
	}
	type object struct {
		OID     string                    `json:"oid"`
		Size    int64                     `json:"size"`
		Actions map[string]map[string]any `json:"actions,omitempty"`
		Error   map[string]any            `json:"error,omitempty"`
	}
	out := struct {
		Transfer string   `json:"transfer"`
		Objects  []object `json:"objects"`
	}{Transfer: "basic"}
	f.mu.Lock()
	storage := f.storage
	f.mu.Unlock()
	link := map[string]any{"href": storage + "/_lfs/" + repo + "/", "header": map[string]string{"X-Storage-Sig": storageSig}}
	f.mu.Lock()
	uploadError := f.lfsUploadError
	f.mu.Unlock()
	for _, o := range in.Objects {
		_, have := f.lfsGet(repo, o.OID)
		if in.Operation == "upload" && uploadError != "" {
			out.Objects = append(out.Objects, object{OID: o.OID, Size: o.Size, Error: map[string]any{"code": 422, "message": uploadError}})
			continue
		}
		obj := object{OID: o.OID, Size: o.Size}
		switch {
		case in.Operation == "download" && !have:
			obj.Error = map[string]any{"code": 404, "message": "object not found"}
		case in.Operation == "download" || !have:
			obj.Actions = map[string]map[string]any{in.Operation: {"href": link["href"].(string) + o.OID, "header": link["header"]}}
		}
		out.Objects = append(out.Objects, obj)
	}
	w.Header().Set("Content-Type", "application/vnd.git-lfs+json")
	_ = json.NewEncoder(w).Encode(out)
	return true
}
