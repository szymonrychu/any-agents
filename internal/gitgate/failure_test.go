package gitgate_test

import (
	"bytes"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/gitgate/gittest"
)

func (e *env) metrics() string {
	e.t.Helper()
	var b strings.Builder
	if err := e.gate.WriteMetrics(&b); err != nil {
		e.t.Fatal(err)
	}
	return b.String()
}

// disk is a directory of the repository on disk, mirror.git or held.git.
func (e *env) disk(name string) string {
	e.t.Helper()
	dirs, _ := filepath.Glob(filepath.Join(e.opts.Dir, "repos", "*", name))
	if len(dirs) != 1 {
		e.t.Fatalf("%s: %v", name, dirs)
	}
	return dirs[0]
}

// alive lists the process groups of the gate in which something still runs.
func (e *env) alive() (pids []int) {
	b, _ := os.ReadFile(e.pids)
	for _, s := range strings.Fields(string(b)) {
		if pid, _ := strconv.Atoi(s); pid > 0 && syscall.Kill(-pid, 0) == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

// until waits for something to become true.
func (e *env) until(what string, ok func() bool) {
	e.t.Helper()
	for deadline := time.Now().Add(time.Minute); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			e.t.Fatalf("never: %s", what)
		}
	}
}

// request sends a request by hand and leaves the connection open.
func (e *env) request(method, path, more, body string) net.Conn {
	e.t.Helper()
	conn, err := net.Dial("tcp", strings.TrimPrefix(e.srv.URL, "http://"))
	if err != nil {
		e.t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(time.Minute))
	_, _ = io.WriteString(conn, method+" "+strings.TrimPrefix(e.gateURL(app), e.srv.URL)+path+" HTTP/1.1\r\nHost: gate\r\n"+
		"X-Test-Agent: implementor\r\nX-Test-Session: s1\r\n"+more+"\r\n"+body)
	return conn
}

func TestRefresh_TriesATransientFailureAgain(t *testing.T) {
	e := newEnv(t, nil)
	w := e.clone("implementor", "s1")
	e.upstream.commit("more", map[string]string{"more": "1\n"})
	e.upstream.ok("push", "-q", "origin", "main", "main:moved")

	e.forge.set(func() { e.forge.failNext = 1 })
	w.ok("fetch", "-q", "origin")
	if m := e.metrics(); !strings.Contains(m, `gate_refresh_failures_total{cause="network"} 1`) {
		t.Errorf("metrics:\n%s", m)
	}

	// What a git that was killed leaves behind.
	if err := os.WriteFile(filepath.Join(e.disk("mirror.git"), "refs", "heads", "moved.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e.upstream.ok("push", "-q", "-f", "origin", "main~1:moved")
	w.ok("fetch", "-q", "origin", "+refs/heads/*:refs/remotes/origin/*")
	if got, want := w.ok("rev-parse", "origin/moved"), e.forge.ref(app, "moved"); got != want {
		t.Errorf("moved is at %s, want %s", got, want)
	}
	if log := e.logs.String(); !strings.Contains(log, "cause=network") || !strings.Contains(log, "cause=ref_lock") {
		t.Error("the log does not tell the causes")
	}

	e.forge.set(func() { e.forge.down = true })
	conn := e.request("GET", "/info/refs?service=git-upload-pack", "Connection: close\r\n", "")
	answer, _ := io.ReadAll(conn)
	_ = conn.Close()
	if a := string(answer); !strings.HasPrefix(a, "HTTP/1.1 503") || !strings.Contains(a, "\r\nRetry-After: ") {
		t.Errorf("the forge is down:\n%s", a)
	}
	if m := e.metrics(); !strings.Contains(m, `gate_refresh_failures_total{cause="network"} 3`) || !strings.Contains(m, `{cause="ref_lock"} 1`) {
		t.Errorf("metrics:\n%s", m)
	}
}

// Locks that a killed process left do not outlive its successor.
func TestNew_RemovesLocksOfADeadProcess(t *testing.T) {
	e := newEnv(t, nil)
	e.clone("implementor", "s1")
	var locks []string
	for _, dir := range []string{"mirror.git", "held.git"} {
		for _, name := range []string{"packed-refs.lock", "HEAD.lock", "refs/heads/main.lock"} {
			locks = append(locks, filepath.Join(e.disk(dir), name))
		}
	}
	e.stop()
	for _, l := range locks {
		if err := os.WriteFile(l, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.start()
	for _, l := range locks {
		if _, err := os.Stat(l); !os.IsNotExist(err) {
			t.Errorf("%s: %v", l, err)
		}
	}
	e.clone("implementor", "s1")
}

// A client that goes away takes everything that runs for it along.
func TestHangUp_LeavesNoGitBehind(t *testing.T) {
	e := newEnv(t, nil)
	e.upstream.commit("large", map[string]string{"large": noise(8 << 20)})
	e.upstream.ok("push", "-q", "origin", "main")
	w := e.clone("implementor", "s1")
	gone := func(what string, conn net.Conn) {
		t.Helper()
		e.until(what+": git runs", func() bool { return len(e.alive()) > 0 })
		_ = conn.Close()
		e.until(what+": git is gone", func() bool { return len(e.alive()) == 0 })
	}

	head := w.ok("rev-parse", "HEAD")
	line := strings.Repeat("0", 40) + " " + head + " " + branch + "\x00report-status"
	push := hex4(len(line)+4) + line + "0000PACK\x00\x00\x00\x02\x00\x00\x00\x03"
	gone("a push", e.request("POST", "/git-receive-pack", "Content-Length: 100000\r\n", push))

	want := hex4(4+5+40+1) + "want " + head + "\n" + "00000009done\n"
	gone("a clone", e.request("POST", "/git-upload-pack", "Content-Length: "+strconv.Itoa(len(want))+"\r\n", want))

	release := make(chan struct{})
	defer close(release)
	e.forge.set(func() { e.forge.every = func() { <-release } })
	gone("a refresh", e.request("GET", "/info/refs?service=git-upload-pack", "", ""))
	e.forge.set(func() { e.forge.every = nil })

	w.commit("one", map[string]string{"one": "1\n"})
	w.held("HEAD:" + branch) // and the gate is as it was
}

// A disk that is full fails a push, and nothing more.
func TestDiskFull(t *testing.T) {
	e := newEnv(t, nil)
	before := e.forge.refs(app)
	w := e.clone("implementor", "s1")
	sha := w.commit("one", map[string]string{"one": noise(1 << 20)})
	for _, command := range []string{"receive-pack --stateless-rpc .", "update-ref refs/held/1 " + sha} {
		if err := os.WriteFile(e.full, []byte(command), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := w.git("push", "origin", "HEAD:"+branch); err == nil || strings.Contains(out, "held for approval") {
			t.Fatalf("%s: %v\n%s", command, err, out)
		}
		if n := e.count("SELECT count(*) FROM changes") + e.count("SELECT count(*) FROM approvals"); n != 0 {
			t.Errorf("%s: %d rows are left", command, n)
		}
	}
	e.upstream.ok("push", "-q", "origin", "main:moved")
	if err := os.WriteFile(e.full, []byte("fetch -q"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := w.git("fetch", "origin"); err == nil || !strings.Contains(out, "503") {
		t.Errorf("a fetch: %v\n%s", err, out)
	}
	if m := e.metrics(); !strings.Contains(m, `{cause="disk"} 1`) {
		t.Errorf("metrics:\n%s", m)
	}
	if err := os.Remove(e.full); err != nil {
		t.Fatal(err)
	}
	e.forge.git(app, "update-ref", "-d", "refs/heads/moved")
	if c := e.change(w.held("HEAD:" + branch)[0]); c.HeadSHA != sha {
		t.Errorf("change %+v", c)
	}
	e.untouched(before, sha)
}

// net/http does not show a Content-Length next to chunks, so no connection
// carries anything after the body of a request.
func TestAttack_ARequestBehindABody(t *testing.T) {
	e := newEnv(t, nil)
	e.clone("implementor", "s1")
	next := "GET " + strings.TrimPrefix(e.gateURL(app), e.srv.URL) + "/info/refs?service=git-upload-pack HTTP/1.1\r\nHost: x\r\nX-Test-Agent: reviewer\r\nX-Test-Session: s2\r\n\r\n"
	for name, r := range map[string][2]string{
		"both lengths":         {"Content-Length: 4\r\nTransfer-Encoding: chunked\r\n", "0\r\n\r\n" + next},
		"an unknown encoding":  {"Transfer-Encoding: xchunked\r\nContent-Length: 4\r\n", "0000" + next},
		"a blank in the name":  {"Transfer-Encoding : chunked\r\nContent-Length: 4\r\n", "0000" + next},
		"two lengths":          {"Content-Length: 4\r\nContent-Length: 40\r\n", "0000" + next},
		"nothing wrong at all": {"Content-Length: 4\r\n", "0000" + next},
	} {
		for _, service := range []string{"/git-receive-pack", "/git-upload-pack", "/nothing"} {
			conn := e.request("POST", service, r[0], r[1])
			answer, err := io.ReadAll(conn)
			_ = conn.Close()
			if err != nil && len(answer) == 0 {
				continue // hung up without a word
			}
			if n := bytes.Count(answer, []byte("HTTP/1.1 ")); n != 1 {
				t.Errorf("%s, %s: %d answers (%v):\n%.300s", name, service, n, err, answer)
			}
		}
	}
}

// One gate for a database, also with a directory of its own.
func TestNew_OneProcessPerDatabase(t *testing.T) {
	e := newEnv(t, nil)
	second := e.opts
	second.Dir = filepath.Join(t.TempDir(), "other")
	refused := func(when string) {
		t.Helper()
		g, err := gitgate.New(second)
		if err == nil {
			g.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "another gate uses this database") {
			t.Fatalf("%s: %v", when, err)
		}
	}
	refused("a second gate")

	// The connection that holds the lock breaks: the gate takes the lock again.
	kill := func() {
		if n := e.count("SELECT count(pg_terminate_backend(pid)) FROM pg_locks WHERE locktype = 'advisory' AND granted AND pid <> pg_backend_pid() AND database = (SELECT oid FROM pg_database WHERE datname = current_database())"); n != 1 {
			t.Fatalf("%d locks", n)
		}
		e.until("the lock is free", func() bool {
			return e.count("SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_database WHERE datname = current_database())") == 0
		})
	}
	kill()
	stop := e.run()
	e.until("the lock is back", func() bool {
		return e.count("SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_database WHERE datname = current_database())") == 1
	})
	refused("after the connection broke")
	stop()

	// Somebody else was faster: the first one ends.
	kill()
	other, err := gitgate.New(second)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := e.gate.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "another gate uses this database") {
		t.Fatalf("the first gate goes on: %v", err)
	}
}

// It runs in the image too: scripts/smoke-image.sh.
func TestCheckGit(t *testing.T) {
	if err := gitgate.CheckGit(t.Context(), "git"); err != nil {
		t.Fatal(err)
	}
}

func TestCheckGit_RefusesOthers(t *testing.T) {
	old := filepath.Join(t.TempDir(), "git")
	for version, want := range map[string]string{"2.44.9": "2.45", "2.45.0": "git-remote-https", "nonsense": "2.45"} {
		gittest.WriteExecutable(t, old, "#!/bin/sh\n[ \"$1\" = version ] && echo git version "+version+"\n")
		if err := gitgate.CheckGit(t.Context(), old); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("version %s: %v", version, err)
		}
	}
}
