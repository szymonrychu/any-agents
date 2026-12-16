package gitgate_test

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/ops"
)

func TestLimits_OfOnePush(t *testing.T) {
	cases := map[string]struct {
		limits gitgate.Limits
		push   func(w *work) []string
		want   string
	}{
		"pack size": {gitgate.Limits{PackBytes: 1 << 20}, func(w *work) []string {
			w.commit("big", map[string]string{"big": noise(3 << 20)})
			return []string{"HEAD:" + branch}
		}, "maximum allowed size"},
		"objects": {gitgate.Limits{Objects: 4}, func(w *work) []string {
			w.commit("many", map[string]string{"a": "1", "b": "2", "c": "3"})
			return []string{"HEAD:" + branch}
		}, "too many objects"},
		"refs": {gitgate.Limits{Refs: 1}, func(w *work) []string {
			w.commit("one", map[string]string{"a": "1"})
			return []string{"HEAD:" + branch, "HEAD:" + branch + "x"}
		}, "too many refs"},
		"commits": {gitgate.Limits{Commits: 2}, func(w *work) []string {
			for _, s := range []string{"1", "2", "3"} {
				w.commit(s, map[string]string{"a": s})
			}
			return []string{"HEAD:" + branch}
		}, "too many new commits"},
		"files": {gitgate.Limits{Files: 2}, func(w *work) []string {
			w.commit("many", map[string]string{"a": "1", "b": "2", "c": "3"})
			return []string{"HEAD:" + branch}
		}, "too many changed files"},
		"disk": {gitgate.Limits{DiskBytes: 1 << 20}, func(w *work) []string {
			w.commit("first", map[string]string{"a": noise(2 << 20)})
			_, _ = w.git("push", "origin", "HEAD:"+branch) // fills it up
			return []string{"HEAD:" + branch + "x"}
		}, "too much data"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, func(o *gitgate.Options) { o.Limits = c.limits })
			before := e.forge.refs(app)
			w := e.clone("implementor", "s1")
			out, err := w.git(append([]string{"push", "origin"}, c.push(w)...)...)
			if err == nil || !strings.Contains(out, c.want) || strings.Contains(out, "held for approval") {
				t.Fatalf("%v\n%s", err, out)
			}
			e.untouched(before, w.ok("rev-parse", "HEAD"))
		})
	}
}

// A session that pushes twice at once is told to wait; another session is not.
func TestLimits_PushesOfOneSession(t *testing.T) {
	e := newEnv(t, func(o *gitgate.Options) { o.Limits.PushesPerSession = 1 })
	w := e.clone("implementor", "s1")
	w.commit("one", map[string]string{"a": "1"})
	// A push that never ends: the commands are there, the pack is not.
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	line := strings.Repeat("0", 40) + " " + w.ok("rev-parse", "HEAD") + " " + branch + "\x00report-status"
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, e.gateURL(app)+"/git-receive-pack", pr)
	req.Header.Set("X-Test-Agent", "implementor")
	req.Header.Set("X-Test-Session", "s1")
	go func() {
		if res, err := http.DefaultClient.Do(req); err == nil {
			_ = res.Body.Close()
		}
	}()
	_, _ = io.WriteString(pw, hex4(len(line)+4)+line+"0000"+"PACK\x00\x00\x00\x02\x00\x00\x00\x03")
	deadline := time.Now().Add(10 * time.Second)
	for {
		out, _ := w.git("push", "origin", "HEAD:"+branch)
		if strings.Contains(out, "already pushing") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the second push was not refused:\n%s", out)
		}
	}
	other := e.clone("implementor", "s2")
	other.commit("two", map[string]string{"b": "1"})
	other.held("HEAD:" + branch + "2")
}

func hex4(n int) string {
	s := strconv.FormatInt(int64(n), 16)
	return strings.Repeat("0", 4-len(s)) + s
}

func TestLimits_TimeEndsAPush(t *testing.T) {
	e := newEnv(t, nil)
	w := e.clone("implementor", "s1")
	e.stop()
	e.opts.Limits.Time = 2 * time.Second
	e.start()
	conn, err := net.Dial("tcp", strings.TrimPrefix(e.srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	line := strings.Repeat("0", 40) + " " + w.ok("rev-parse", "HEAD") + " " + branch + "\x00report-status"
	body := hex4(len(line)+4) + line + "0000PACK\x00\x00\x00\x02\x00\x00\x00\x03"
	path := strings.TrimPrefix(e.gateURL(app), e.srv.URL)
	_, _ = io.WriteString(conn, "POST "+path+"/git-receive-pack HTTP/1.1\r\nHost: gate\r\nX-Test-Agent: a\r\nX-Test-Session: s1\r\nContent-Length: 100000\r\n\r\n"+body)
	_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	began := time.Now()
	_, err = io.Copy(io.Discard, conn)
	if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("the push was still open after 20 seconds")
	}
	if d := time.Since(began); d < time.Second {
		t.Fatalf("it ended after %s", d)
	}
}

// What a client may send by hand instead of git.
func TestPush_BrokenRequests(t *testing.T) {
	e := newEnv(t, nil)
	before := e.forge.refs(app)
	w := e.clone("implementor", "s1")
	head := w.ok("rev-parse", "HEAD")
	zero := strings.Repeat("0", 40)
	cmd := func(old, sha, ref string) string {
		l := old + " " + sha + " " + ref + "\x00report-status"
		return hex4(len(l)+4) + l + "0000"
	}
	for name, body := range map[string]string{
		"empty":                "",
		"garbage":              "hello",
		"bad length":           "0003",
		"bad ids":              cmd("x", "y", branch),
		"no pack":              cmd(zero, strings.Repeat("1", 40), branch),
		"unknown object":       cmd(zero, strings.Repeat("1", 40), branch) + "PACK\x00\x00\x00\x02\x00\x00\x00\x00" + "\x02\x9d\x08\x82\x3b\xd8\xa8\xea\xb5\x10\xad\x6a\xc7\x5c\x82\x3c\xfd\x3e\xd3\x1e",
		"ref outside of refs":  cmd(zero, head, "HEAD"),
		"ref with a new line":  cmd(zero, head, "refs/heads/a\nok refs/heads/b"),
		"ref that climbs":      cmd(zero, head, "refs/heads/../../x"),
		"wrong old value":      cmd(head, head, branch),
		"endless list of refs": strings.Repeat(hex4(84+len(branch)+4)+zero+" "+head+" "+branch+"  ", 4000),
	} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, e.gateURL(app)+"/git-receive-pack", bytes.NewReader([]byte(body)))
		req.Header.Set("X-Test-Agent", "implementor")
		req.Header.Set("X-Test-Session", "s1")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			continue // the gate hung up, also fine
		}
		answer, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if strings.Contains(string(answer), "held for approval") || strings.Contains(string(answer), "\nok ") {
			t.Errorf("%s: %d %q", name, res.StatusCode, answer)
		}
	}
	e.untouched(before)
	if n := e.count("SELECT count(*) FROM changes"); n != 0 {
		t.Errorf("%d changes", n)
	}
	w.commit("one", map[string]string{"a": "1"})
	w.held("HEAD:" + branch) // and it still works
}

func TestRetention_RemovesContentAndMirrors(t *testing.T) {
	e := newEnv(t, nil)
	w, id, sha := heldOne(e)
	ctx := person(t.Context())
	if err := e.decide(id, contract.DecisionReject, "", "no"); err != nil {
		t.Fatal(err)
	}
	refused := w.commit("force me", map[string]string{"model": "version https://git-lfs.github.com/spec/v1\n"})
	_, _ = w.git("push", "origin", "HEAD:"+branch)
	held := func(object string) bool {
		dirs, _ := filepath.Glob(filepath.Join(e.opts.Dir, "repos", "*", "held.git"))
		if len(dirs) != 1 {
			return false
		}
		_, err := (&work{t: t, dir: dirs[0], env: cleanEnv(t.TempDir())}).git("--git-dir=.", "cat-file", "-e", object)
		return err == nil
	}
	if !held(sha) || !held(refused) {
		t.Fatal("the pushed objects are not there")
	}
	if err := e.gate.Clean(); err != nil {
		t.Fatal(err)
	}
	if !held(sha) || held(refused) {
		t.Fatalf("after a clean-up: the held commit is there: %v, the refused one: %v", held(sha), held(refused))
	}
	if p := e.patch(id, ""); !strings.Contains(p, "+1") {
		t.Fatalf("the patch of a fresh change:\n%s", p)
	}
	w.ok("reset", "-q", "--soft", "origin/main") // nothing of the first change is left in the history
	keeps := w.commit("keep", map[string]string{"model": "x\n"})
	e.clock.Advance(20 * 24 * time.Hour)
	second := w.held("HEAD:" + branch)[0]
	e.clock.Advance(15 * 24 * time.Hour)
	if err := e.gate.Clean(); err != nil {
		t.Fatal(err)
	}
	if held(sha) || !held(keeps) {
		t.Fatalf("after the retention of the first: first %v, second %v", held(sha), held(keeps))
	}
	if _, err := e.gate.ChangePatchGet(ctx, contract.ChangePatchIn{ID: id}); code(err) != ops.CodeNotFound {
		t.Errorf("the patch of an old change: %v", err)
	}
	if c := e.change(id); len(c.Files) != 1 {
		t.Errorf("the record of the old change: %+v", c)
	}
	if err := e.decide(second, contract.DecisionReject, "", ""); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(40 * 24 * time.Hour)
	if err := e.gate.Clean(); err != nil {
		t.Fatal(err)
	}
	if dirs, _ := os.ReadDir(filepath.Join(e.opts.Dir, "repos")); len(dirs) != 0 {
		t.Errorf("an unused mirror is still there: %v", dirs)
	}
	e.clone("implementor", "s3") // and it comes back when it is needed
}

func TestNew_OneProcessPerDirectory(t *testing.T) {
	e := newEnv(t, nil)
	if _, err := gitgate.New(e.opts); err == nil || !strings.Contains(err.Error(), "another process") {
		t.Fatalf("a second gate on the same directory: %v", err)
	}
}

func TestServe_StopsWithItsContext(t *testing.T) {
	e := newEnv(t, nil)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- e.gate.Serve(ctx, ln) }()
	res, err := http.Get("http://" + ln.Addr().String() + "/nothing")
	if err != nil || res.StatusCode != http.StatusNotFound {
		t.Fatalf("%v, %v", res, err)
	}
	_ = res.Body.Close()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not stop")
	}
}

// A few objects that unfold to ten billion files: no diff may start on them,
// also when only a commit in the middle has them.
func TestLimits_ATreeThatUnfolds(t *testing.T) {
	for _, removed := range []bool{false, true} {
		t.Run("removed again "+strconv.FormatBool(removed), func(t *testing.T) {
			e := newEnv(t, nil)
			before := e.forge.refs(app)
			w := e.clone("implementor", "s1")
			w.write(map[string]string{"blob": "ghp_" + strings.Repeat("a", 36) + "\n"})
			entry := "100644 blob " + w.ok("hash-object", "-w", "blob")
			for range 10 {
				var tree strings.Builder
				for i := range 10 {
					tree.WriteString(entry + "\t" + strconv.Itoa(i) + "\n")
				}
				entry = "040000 tree " + w.pipe(tree.String(), "mktree")
			}
			sha := w.ok("commit-tree", "-p", "HEAD", "-m", "bomb", strings.Fields(entry)[2])
			if removed {
				sha = w.ok("commit-tree", "-p", sha, "-m", "fine again", "HEAD^{tree}")
			}
			began := time.Now()
			out, err := w.git("push", "origin", sha+":"+branch)
			if err == nil || !strings.Contains(out, "too many files") {
				t.Fatalf("%v\n%s", err, out)
			}
			if d := time.Since(began); d > 20*time.Second {
				t.Errorf("it took %s", d)
			}
			e.untouched(before, sha)
		})
	}
}

// A file that packs well and is huge once it is unpacked.
func TestLimits_AHugeFile(t *testing.T) {
	e := newEnv(t, func(o *gitgate.Options) { o.Limits.PackBytes = 2 << 20 })
	before := e.forge.refs(app)
	w := e.clone("implementor", "s1")
	sha := w.commit("zeros", map[string]string{"zeros": strings.Repeat("0", 30<<20)})
	if out, err := w.git("push", "origin", "HEAD:"+branch); err == nil || !strings.Contains(out, "file is larger") {
		t.Fatalf("%v\n%s", err, out)
	}
	e.untouched(before, sha)
}
