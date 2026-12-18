package gitgate_test

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/ops"
)

const attributes = "*.bin filter=lfs diff=lfs merge=lfs -text\n*.txt filter=lfs diff=lfs merge=lfs -text\n"

func oidOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// lfsClone is an agent with the real git-lfs client and a clone of the repository through the gate.
func (e *env) lfsClone(name, session string) *work {
	e.t.Helper()
	if _, err := exec.LookPath("git-lfs"); err != nil {
		e.t.Fatal("git-lfs is not installed: mise install")
	}
	w := e.agent(name, session)
	w.ok("lfs", "install", "--skip-repo")
	w.ok("clone", "-q", e.gateURL(app), ".")
	w.ok("lfs", "install", "--local")
	return w
}

// lfsUpstream puts LFS files on the forge, as a person who pushes with git-lfs would.
func (e *env) lfsUpstream(files map[string][]byte) {
	e.t.Helper()
	tree := map[string]string{".gitattributes": attributes}
	for name, content := range files {
		e.forge.lfsPut(app, content)
		tree[name] = pointerOf(content)
	}
	e.upstream.commit("lfs", tree)
	e.upstream.ok("push", "-q", "origin", "main")
}

// lfsCall is a request to the LFS endpoint of a repository, as an agent sends it.
func (e *env) lfsCall(method, repo, path, agent string, body any) (int, string) {
	e.t.Helper()
	return e.lfsCallAs("s1", method, repo, path, agent, body)
}

func (e *env) lfsCallAs(session, method, repo, path, agent string, body any) (int, string) {
	e.t.Helper()
	var in io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		in = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			e.t.Fatal(err)
		}
		in = bytes.NewReader(raw)
	}
	url := e.gateURL(repo) + ".git/info/lfs/" + path
	if strings.HasPrefix(path, "http") {
		url = path
	}
	req, err := http.NewRequest(method, url, in)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("X-Test-Agent", agent)
	req.Header.Set("X-Test-Session", session)
	req.Header.Set("Accept", "application/vnd.git-lfs+json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out)
}

type batchObject struct {
	OID     string `json:"oid"`
	Size    int64  `json:"size"`
	Actions map[string]struct {
		Href   string            `json:"href"`
		Header map[string]string `json:"header"`
	} `json:"actions"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (e *env) batch(repo, operation, agent string, objects ...map[string]any) (int, []batchObject, string) {
	e.t.Helper()
	status, body := e.lfsCall("POST", repo, "objects/batch", agent, map[string]any{"operation": operation, "transfers": []string{"basic"}, "objects": objects})
	var out struct {
		Objects []batchObject `json:"objects"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	return status, out.Objects, body
}

func object(content []byte) map[string]any {
	return map[string]any{"oid": oidOf(content), "size": len(content)}
}

// lfsObjects lists the objects that the gate keeps for the repositories.
func (e *env) lfsObjects() []string {
	files, _ := filepath.Glob(filepath.Join(e.opts.Dir, "repos", "*", "lfs", "??", "*"))
	return files
}

func TestLFS_CloneGetsTheObjectsThroughTheGateAndNeverTheLinkOfTheForge(t *testing.T) {
	e := newEnv(t, nil)
	content := bytes.Repeat([]byte("model weights "), 5000)
	e.lfsUpstream(map[string][]byte{"model.bin": content})
	w := e.lfsClone("implementor", "s1")
	if got, _ := os.ReadFile(filepath.Join(w.dir, "model.bin")); !bytes.Equal(got, content) {
		t.Fatalf("model.bin has %d bytes: %.60q", len(got), got)
	}
	status, _, body := e.batch(app, "download", "implementor", object(content))
	if status != http.StatusOK || strings.Contains(body, storageSig) || strings.Contains(body, e.forge.storage) || !strings.Contains(body, e.srv.URL) {
		t.Errorf("the batch answer of the gate: %d %s", status, body)
	}
	if status, _, body := e.batch(app, "download", "implementor", object([]byte("nobody has it"))); status != http.StatusOK || !strings.Contains(body, `"code":404`) {
		t.Errorf("an object that the forge does not have: %d %s", status, body)
	}
}

func TestLFS_APushIsHeldAndTheObjectsGoToTheForgeOnApproval(t *testing.T) {
	e := newEnv(t, nil)
	before := e.forge.refs(app)
	w := e.lfsClone("implementor", "s1")
	text := []byte("plain notes\n")
	sha := w.commit("notes", map[string]string{".gitattributes": attributes, "notes.txt": string(text)})
	id := w.held("HEAD:" + branch)[0]
	e.untouched(before, sha)
	if n := e.forge.lfsCount(app); n != 0 {
		t.Fatalf("the forge has %d objects before approval", n)
	}
	c := e.change(id)
	var file *contract.ChangeFile
	for _, f := range c.Files {
		if f.Path == "notes.txt" {
			file = &f
		}
	}
	if file == nil || file.LFS == nil || file.LFS.NewSize != int64(len(text)) || file.LFS.OldSize != 0 || !file.Binary {
		t.Fatalf("the files of the change: %+v", c.Files)
	}
	if b, err := e.gate.ChangeBlobGet(person(t.Context()), contract.ChangeBlobIn{ID: id, Path: "notes.txt", Side: contract.SideNew}); err != nil || b.Text != string(text) {
		t.Errorf("the object through the blob read: %+v, %v", b, err)
	}
	if d, err := e.gate.ChangeFileGet(person(t.Context()), contract.ChangeFileIn{ID: id, Path: "notes.txt"}); err != nil || len(d.Hunks) != 0 {
		t.Errorf("the pointer is shown as a diff: %+v, %v", d, err)
	}
	defer e.run()()
	e.approve(id)
	e.wait(id, contract.ChangePushed)
	if got, ok := e.forge.lfsGet(app, oidOf(text)); !ok || !bytes.Equal(got, text) || e.forge.ref(app, branch) != sha {
		t.Fatalf("at the forge: object %v, branch %s", ok, e.forge.ref(app, branch))
	}
	if len(e.lfsObjects()) != 1 {
		t.Fatalf("the gate keeps %v", e.lfsObjects())
	}
	for _, f := range e.lfsObjects() {
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(f, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.gate.Clean(); err != nil {
		t.Fatal(err)
	}
	if left := e.lfsObjects(); len(left) != 0 {
		t.Errorf("the objects of a pushed change are kept: %v", left)
	}
}

func TestLFS_ObjectsAreSearchedLikeFilesAndWhatIsNotReadNeedsAcknowledgement(t *testing.T) {
	e := newEnv(t, nil)
	w := e.lfsClone("implementor", "s1")
	token := "ghp_" + strings.Repeat("Ab1", 12)
	w.commit("files", map[string]string{".gitattributes": attributes, "notes.txt": "GH=" + token + "\n", "model.bin": "a\x00binary"})
	id := w.held("HEAD:" + branch)[0]
	c := e.change(id)
	if warned(c, contract.WarnSecret, "notes.txt") == nil || c.Hidden.Count == 0 || strings.Contains(strings.Join([]string{c.Title}, ""), token) {
		t.Fatalf("warnings %+v, hidden %+v", c.Warnings, c.Hidden)
	}
	if b, err := e.gate.ChangeBlobGet(person(t.Context()), contract.ChangeBlobIn{ID: id, Path: "notes.txt", Side: contract.SideNew}); err != nil || strings.Contains(b.Text, token) || !strings.Contains(b.Text, "REDACTED") {
		t.Errorf("the object of a text file: %+v, %v", b, err)
	}
	if b, err := e.gate.ChangeBlobGet(person(t.Context()), contract.ChangeBlobIn{ID: id, Path: "model.bin", Side: contract.SideNew}); err != nil || !b.Binary || b.Text != "" {
		t.Errorf("the object of a binary file: %+v, %v", b, err)
	}
	if err := e.decide(id, contract.DecisionApprove, c.HeadSHA, ""); code(err) != ops.CodeConflict {
		t.Errorf("approving what is not read: %v", err)
	}
}

func TestLFS_AMissingObjectRefusesThePushAndAnObjectOfTheForgeDoesNot(t *testing.T) {
	e := newEnv(t, nil)
	before := e.forge.refs(app)
	w := e.clone("implementor", "s1")
	missing := []byte("never uploaded")
	sha := w.commit("pointer", map[string]string{"model.bin": pointerOf(missing)})
	out, err := w.git("push", "origin", "HEAD:"+branch)
	if err == nil || !strings.Contains(out, "LFS") || !strings.Contains(out, oidOf(missing)[:12]) || !strings.Contains(out, "model.bin") || strings.Contains(out, "held") {
		t.Fatalf("a push with a missing object: %v\n%s", err, out)
	}
	e.untouched(before, sha)

	there := []byte("the forge has this")
	e.forge.lfsPut(app, there)
	w.ok("checkout", "-q", "-B", "second", "origin/main")
	w.commit("pointer", map[string]string{"model.bin": pointerOf(there)})
	if c := e.change(w.held("HEAD:" + branch)[0]); warned(c, contract.WarnNotScanned, "model.bin") == nil {
		t.Errorf("no warning that the object of the forge is not checked: %+v", c.Warnings)
	}
}

func TestLFS_WrongHashOrSizeIsRefusedAndNothingIsKept(t *testing.T) {
	e := newEnv(t, nil)
	e.clone("implementor", "s0")
	content := []byte("twelve bytes")
	status, objects, body := e.batch(app, "upload", "implementor", object(content))
	if status != http.StatusOK || len(objects) != 1 || objects[0].Actions["upload"].Href == "" || strings.Contains(body, storageSig) {
		t.Fatalf("the batch answer: %d %s", status, body)
	}
	href := objects[0].Actions["upload"].Href
	if status, body := e.lfsCall("PUT", app, href, "implementor", []byte("not the object")); status != http.StatusUnprocessableEntity || !strings.Contains(body, "message") {
		t.Errorf("another content of the same size: %d %s", status, body)
	}
	if status, _ := e.lfsCall("PUT", app, href, "implementor", append(content, '!')); status != http.StatusUnprocessableEntity {
		t.Errorf("another size: %d", status)
	}
	if status, _ := e.lfsCall("PUT", app, href, "implementor", []byte("small")); status != http.StatusUnprocessableEntity {
		t.Errorf("a shorter body: %d", status)
	}
	if left := e.lfsObjects(); len(left) != 0 {
		t.Fatalf("the gate keeps %v", left)
	}
	if status, _ := e.lfsCall("PUT", app, href, "implementor", content); status != http.StatusOK {
		t.Errorf("the right object: %d", status)
	}
	w := e.clone("implementor", "s1")
	w.commit("pointer", map[string]string{"model.bin": pointerOf(content)})
	w.held("HEAD:" + branch)
}

func (e *env) addRepository(name, path string, agents ...string) {
	e.t.Helper()
	e.forge.create(path)
	r := e.repository(name, path)
	r.Spec.Agents = agents
	e.repos.mu.Lock()
	e.repos.list = append(e.repos.list, r)
	e.repos.mu.Unlock()
	if agents[0] == "*" {
		e.agent("implementor", "s0").ok("clone", "-q", e.gateURL(path), ".")
	}
}

func TestLFS_ObjectsOfOneRepositoryAreNeverSeenThroughAnother(t *testing.T) {
	e := newEnv(t, nil)
	e.clone("implementor", "s0")
	e.addRepository("app-b", "example-owner/app-b", "*")
	e.addRepository("app-c", "example-owner/app-c", "kagent/somebody-else")
	content := []byte("only for a")
	_, objects, _ := e.batch(app, "upload", "implementor", object(content))
	if status, _ := e.lfsCall("PUT", app, objects[0].Actions["upload"].Href, "implementor", content); status != http.StatusOK {
		t.Fatalf("upload to a: %d", status)
	}
	other := []byte("held nowhr")
	b := "example-owner/app-b"
	same := func(what string, a, b func() (int, string)) {
		t.Helper()
		sa, ba := a()
		sb, bb := b()
		if sa != sb || ba != bb {
			t.Errorf("%s: the held object gets %d %q, an unknown one %d %q", what, sa, ba, sb, bb)
		}
	}
	oid := oidOf(content)
	same("download batch", func() (int, string) {
		s, _, body := e.batch(b, "download", "implementor", object(content))
		return s, strings.ReplaceAll(body, oid, "OID")
	}, func() (int, string) {
		s, _, body := e.batch(b, "download", "implementor", object(other))
		return s, strings.ReplaceAll(body, oidOf(other), "OID")
	})
	same("object", func() (int, string) {
		return e.lfsCall("GET", b, "objects/"+oid+"?size="+itoa(len(content)), "implementor", nil)
	}, func() (int, string) {
		return e.lfsCall("GET", b, "objects/"+oidOf(other)+"?size="+itoa(len(content)), "implementor", nil)
	})
	_, up, _ := e.batch(b, "upload", "implementor", object(content))
	if len(up) != 1 || up[0].Actions["upload"].Href == "" {
		t.Errorf("the gate says that b has the object a has: %+v", up)
	}
	notAllowed := func(path string) (int, string) {
		return e.lfsCall("POST", "example-owner/app-c", path, "implementor", map[string]any{"operation": "upload", "objects": []any{object(content)}})
	}
	missing := func(path string) (int, string) {
		return e.lfsCall("POST", "example-owner/nothing", path, "implementor", map[string]any{"operation": "upload", "objects": []any{object(content)}})
	}
	same("a repository of another agent", func() (int, string) { return notAllowed("objects/batch") }, func() (int, string) { return missing("objects/batch") })
	if status, _ := e.lfsCall("PUT", "example-owner/app-c", "objects/"+oid+"?size="+itoa(len(content)), "implementor", content); status != http.StatusNotFound {
		t.Errorf("an upload to a repository of another agent: %d", status)
	}
	if n := len(e.lfsObjects()); n != 1 {
		t.Errorf("the gate keeps %v", e.lfsObjects())
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestLFS_AFailedUploadAtApprovalLeavesTheBranchAloneAndARetryWorks(t *testing.T) {
	e := newEnv(t, nil)
	w := e.lfsClone("implementor", "s1")
	text := []byte("for the forge\n")
	sha := w.commit("notes", map[string]string{".gitattributes": attributes, "notes.txt": string(text)})
	id := w.held("HEAD:" + branch)[0]
	e.forge.set(func() { e.forge.lfsFailPut = true })
	defer e.run()()
	e.approve(id)
	e.until("the error is shown", func() bool { return e.change(id).PushError != "" })
	if c := e.change(id); c.State != contract.ChangePushing || e.forge.ref(app, branch) != "" || e.forge.pushCount() != 0 {
		t.Fatalf("change %+v, branch %q, pushes %d", c, e.forge.ref(app, branch), e.forge.pushCount())
	}
	e.forge.set(func() { e.forge.lfsFailPut = false })
	e.clock.Advance(time.Hour)
	e.wait(id, contract.ChangePushed)
	if _, ok := e.forge.lfsGet(app, oidOf(text)); !ok || e.forge.ref(app, branch) != sha {
		t.Fatalf("object %v, branch %q", ok, e.forge.ref(app, branch))
	}
}

func TestLFS_ALinkOfTheForgeThatLeadsAnywhereButTheStorageIsNotFetched(t *testing.T) {
	var hits atomic.Int32
	count := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1); _, _ = io.WriteString(w, "secret") })
	for name, start := range map[string]func(e *env) string{
		"another host that is private": func(e *env) string {
			s := httptest.NewUnstartedServer(count)
			s.TLS = &tls.Config{Certificates: e.forge.srv.TLS.Certificates}
			s.StartTLS()
			t.Cleanup(s.Close)
			return s.URL
		},
		"plain http": func(*env) string {
			s := httptest.NewServer(count)
			t.Cleanup(s.Close)
			return s.URL
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			e.clone("implementor", "s0")
			content := []byte("kept by the forge")
			e.forge.lfsPut(app, content)
			e.forge.set(func() { e.forge.storage = start(e) })
			hits.Store(0)
			status, _ := e.lfsCall("GET", app, "objects/"+oidOf(content)+"?size="+itoa(len(content)), "implementor", nil)
			if status == http.StatusOK || hits.Load() != 0 {
				t.Errorf("status %d, the other host got %d requests", status, hits.Load())
			}
		})
	}
}

func TestLFS_OneSessionCannotUseUpTheRoomOfOthers(t *testing.T) {
	e := newEnv(t, func(o *gitgate.Options) { o.Limits.LFSPushBytes = 100 })
	e.clone("implementor", "s0")
	first, second := bytes.Repeat([]byte("a"), 100), bytes.Repeat([]byte("b"), 60)
	big := bytes.Repeat([]byte("c"), 150)
	_, objects, _ := e.batch(app, "upload", "implementor", object(big))
	if len(objects) != 1 || objects[0].Error == nil || objects[0].Actions["upload"].Href != "" {
		t.Errorf("an object above the limit of a push: %+v", objects)
	}
	conn := e.request("PUT", ".git/info/lfs/objects/"+oidOf(first)+"?size=100", "Content-Length: 100\r\n", "")
	defer func() { _ = conn.Close() }()
	time.Sleep(300 * time.Millisecond)
	href := e.gateURL(app) + ".git/info/lfs/objects/" + oidOf(second) + "?size=60"
	if status, _ := e.lfsCallAs("s1", "PUT", app, href, "implementor", second); status != http.StatusInsufficientStorage {
		t.Errorf("the same session, which holds room that it does not use: %d", status)
	}
	if status, _ := e.lfsCallAs("s2", "PUT", app, href, "implementor", second); status != http.StatusOK {
		t.Errorf("another session: %d", status)
	}
}

func TestLFS_TheQuarantineAnswersTheSameForObjectsOfOtherSessions(t *testing.T) {
	e := newEnv(t, nil)
	e.clone("implementor", "s0")
	content := []byte("kept for s1")
	_, objects, _ := e.batch(app, "upload", "implementor", object(content))
	if status, _ := e.lfsCall("PUT", app, objects[0].Actions["upload"].Href, "implementor", content); status != http.StatusOK {
		t.Fatalf("upload: %d", status)
	}
	for name, probe := range map[string]map[string]any{"the same": object(content), "another size": {"oid": oidOf(content), "size": 7}, "unknown": object([]byte("nobody sent this"))} {
		status, got, body := e.batch(app, "upload", "implementor", probe)
		if status != http.StatusOK || len(got) != 1 || got[0].Actions["upload"].Href == "" || got[0].Error != nil {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	href := e.gateURL(app) + ".git/info/lfs/objects/" + oidOf(content) + "?size=7"
	wrong, _ := e.lfsCallAs("s2", "PUT", app, href, "implementor", []byte("seven b"))
	other := e.gateURL(app) + ".git/info/lfs/objects/" + oidOf([]byte("nobody sent this")) + "?size=7"
	unknown, _ := e.lfsCallAs("s2", "PUT", app, other, "implementor", []byte("seven b"))
	if wrong != unknown {
		t.Errorf("a wrong upload of a kept object gets %d, of an unknown one %d", wrong, unknown)
	}
}

func TestLFS_WhatTheForgeSaysAtApprovalIsCleanedOfCredentialsAndLinks(t *testing.T) {
	e := newEnv(t, nil)
	w := e.lfsClone("implementor", "s1")
	w.commit("notes", map[string]string{".gitattributes": attributes, "notes.txt": "x\n"})
	id := w.held("HEAD:" + branch)[0]
	e.forge.set(func() {
		e.forge.lfsUploadError = "refused, see https://storage.example.com/x?sig=SIGNEDSECRET with " + e.forge.write
	})
	defer e.run()()
	e.approve(id)
	c := e.wait(id, contract.ChangeFailed)
	if strings.Contains(c.PushError, "SIGNEDSECRET") || strings.Contains(c.PushError, e.forge.write) || strings.Contains(c.PushError, "storage.example.com") || !strings.Contains(c.PushError, "refused") {
		t.Errorf("the reason: %q", c.PushError)
	}
}

func TestLFS_ABranchPushThatFailsSaysThatTheObjectsWereSent(t *testing.T) {
	e := newEnv(t, nil)
	w := e.lfsClone("implementor", "s1")
	w.commit("notes", map[string]string{".gitattributes": attributes, "notes.txt": "x\n"})
	id := w.held("HEAD:" + branch)[0]
	e.forge.set(func() { e.forge.failPost = true })
	defer e.run()()
	e.approve(id)
	e.until("the error is shown", func() bool { return e.change(id).PushError != "" })
	e.clock.Advance(time.Hour)
	c := e.wait(id, contract.ChangeFailed)
	if !strings.Contains(c.PushError, "Git LFS objects were sent to the forge") {
		t.Errorf("the reason: %q", c.PushError)
	}
}
