package gitgate_test

import (
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/gitgate"
)

var protocols = []string{"0", "2"}

func TestClone_ComesFromTheForgeThroughTheMirror(t *testing.T) {
	for _, v := range protocols {
		t.Run("protocol v"+v, func(t *testing.T) {
			e := newEnv(t, nil)
			w := e.clone("implementor", "s1", "protocol.version", v)
			if got, want := w.ok("rev-parse", "origin/main"), e.forge.ref(app, "main"); got != want {
				t.Fatalf("cloned %s, the forge has %s", got, want)
			}
			if got := w.ok("symbolic-ref", "refs/remotes/origin/HEAD"); got != "refs/remotes/origin/main" {
				t.Fatalf("HEAD is %s", got)
			}
			// News of the forge, also a branch that went away and one that takes its name as a directory.
			e.upstream.ok("push", "-q", "origin", "main:refs/heads/topic", "main:refs/tags/v1", "main:refs/pull/7/head")
			w.ok("fetch", "-q", "--prune", "origin")
			next := e.upstream.commit("second", map[string]string{"b.txt": "b\n"})
			e.upstream.ok("push", "-q", "origin", ":refs/heads/topic", "main")
			e.upstream.ok("push", "-q", "origin", "main:refs/heads/topic/a")
			w.ok("fetch", "-q", "--prune", "origin")
			if got := w.ok("for-each-ref", "--format=%(refname)", "refs/remotes/origin", "refs/tags"); got != "refs/remotes/origin/HEAD\nrefs/remotes/origin/main\nrefs/remotes/origin/topic/a\nrefs/tags/v1" {
				t.Fatalf("refs after the fetch:\n%s", got)
			}
			w.ok("fetch", "-q", "origin", "refs/pull/7/head")
			if got := w.ok("rev-parse", "origin/main"); got != next {
				t.Fatalf("main is %s, want %s", got, next)
			}
			shallow := e.agent("implementor", "s1", "protocol.version", v)
			shallow.ok("clone", "-q", "--depth=1", e.gateURL(app)+".git", ".")
			if got := shallow.ok("rev-list", "--count", "HEAD"); got != "1" {
				t.Fatalf("the shallow clone has %s commits", got)
			}
		})
	}
}

// A public repository is read without any credential, and the gate sends none.
func TestClone_WithoutAReadCredentialSendsNoAuthorization(t *testing.T) {
	e := newEnv(t, nil)
	e.forge.set(func() { e.forge.public = true })
	e.repos.edit(func(r *v1alpha1.Repository) { r.Spec.ReadCredentialRef = nil })
	w := e.clone("implementor", "s1")
	if got, want := w.ok("rev-parse", "origin/main"), e.forge.ref(app, "main"); got != want {
		t.Fatalf("cloned %s, the forge has %s", got, want)
	}
	if requests, auths := e.forge.seen(); requests == 0 || auths != 0 {
		t.Fatalf("the forge saw %d requests, %d with an Authorization header", requests, auths)
	}
}

// A named credential that is missing never turns into a read without one.
func TestClone_AMissingReadCredentialIsSaidAndTheForgeIsNotAsked(t *testing.T) {
	e := newEnv(t, nil)
	e.forge.set(func() { e.forge.public = true })
	e.repos.edit(func(r *v1alpha1.Repository) {
		r.Spec.ReadCredentialRef = &v1alpha1.SecretKeyReference{Name: "gone-secret", Key: "read"}
	})
	before, _ := e.forge.seen()
	w := e.agent("implementor", "s1")
	out, err := w.git("clone", "-q", e.gateURL(app), ".")
	if err == nil || !strings.Contains(out, "no credential to read this repository") || strings.Contains(out, "try again") || strings.Contains(out, "gone-secret") {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	if after, _ := e.forge.seen(); after != before {
		t.Fatalf("the forge was asked %d times", after-before)
	}
}

// A push without a write credential is refused before anything is held.
func TestPush_AMissingWriteCredentialIsRefusedAtOnce(t *testing.T) {
	e := newEnv(t, nil)
	w := e.clone("implementor", "s1")
	w.commit("one", map[string]string{"one": "1\n"})
	e.repos.edit(func(r *v1alpha1.Repository) {
		r.Spec.WriteCredentialRef = &v1alpha1.SecretKeyReference{Name: "gone-secret", Key: "write"}
	})
	out, err := w.git("push", "origin", "HEAD:refs/heads/kagent/one")
	if err == nil || !strings.Contains(out, "no credential to push to this repository") || !strings.Contains(out, "owner") || strings.Contains(out, "gone-secret") {
		t.Fatalf("push: %v\n%s", err, out)
	}
	if n := e.count("SELECT count(*) FROM changes") + e.count("SELECT count(*) FROM approvals"); n != 0 {
		t.Fatalf("%d changes and approvals exist", n)
	}
	e.repos.edit(func(r *v1alpha1.Repository) {
		r.Spec.WriteCredentialRef = &v1alpha1.SecretKeyReference{Name: "down", Key: "write"}
	})
	if out, err := w.git("push", "origin", "HEAD:refs/heads/kagent/one"); err == nil || !strings.Contains(out, "try again") {
		t.Fatalf("push while Kubernetes does not answer: %v\n%s", err, out)
	}
}

// noise is text that does not compress, so a pack of it has about its size.
func noise(n int) string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-_"
	var b strings.Builder
	for i := range n {
		if i%80 == 79 {
			b.WriteByte('\n')
			continue
		}
		b.WriteByte(digits[rand.IntN(len(digits))])
	}
	return b.String()
}

func TestPush_IsHeldAndNothingReachesTheForge(t *testing.T) {
	cases := map[string]struct {
		config []string
		clone  []string
		size   int
	}{
		"small":                     {size: 10},
		"over 1 MiB, chunked":       {size: 3 << 20},
		"over 1 MiB, with a length": {size: 3 << 20, config: []string{"http.postBuffer", "20000000"}},
		"shallow clone":             {size: 10, clone: []string{"--depth=1"}},
		"partial clone":             {size: 10, clone: []string{"--filter=blob:none"}},
	}
	for name, c := range cases {
		for _, v := range protocols {
			t.Run(name+", protocol v"+v, func(t *testing.T) {
				e := newEnv(t, nil)
				e.upstream.commit("second", map[string]string{"b.txt": "b\n"})
				e.upstream.ok("push", "-q", "origin", "main")
				before := e.forge.refs(app)
				w := e.agent("implementor", "s1", append([]string{"protocol.version", v}, c.config...)...)
				w.ok(append(append([]string{"clone", "-q"}, c.clone...), e.gateURL(app), ".")...)
				one := w.commit("add data", map[string]string{"data.txt": noise(c.size)})
				two := w.commit("explain data", map[string]string{"README.md": "# app\n\nSee data.txt.\n"})
				ids := w.held("HEAD:refs/heads/kagent/data")
				if len(ids) != 1 {
					t.Fatalf("changes %v", ids)
				}
				e.untouched(before, one, two)

				got := e.change(ids[0])
				if got.State != contract.ChangePending || got.HeadSHA != two || got.Ref != "refs/heads/kagent/data" || got.Repository != app ||
					got.SessionID != "s1" || got.ApprovalID == "" || got.TargetBranch != "main" || got.BaseSHA != e.forge.ref(app, "main") || got.UpstreamSHA != "" || got.Version != 1 {
					t.Fatalf("change %+v", got)
				}
				if len(got.Commits) != 2 || got.Commits[0].SHA != one || got.Commits[1].Subject != "explain data" || got.Title != "explain data" || got.Commits[0].Author != "Robot" {
					t.Fatalf("commits %+v", got.Commits)
				}

				// After the approval exactly that commit is there.
				stop := e.run()
				defer stop()
				e.approve(ids[0])
				pushed := e.wait(ids[0], contract.ChangePushed)
				if at := e.forge.ref(app, "refs/heads/kagent/data"); at != two || pushed.PushedAt == nil {
					t.Fatalf("the forge has %s, want %s", at, two)
				}
			})
		}
	}
}

func TestPush_TwoRefsInOnePushAreTwoChanges(t *testing.T) {
	e := newEnv(t, nil)
	before := e.forge.refs(app)
	w := e.clone("implementor", "s1")
	one := w.commit("one", map[string]string{"one": "1\n"})
	w.ok("branch", "one")
	two := w.commit("two", map[string]string{"two": "2\n"})
	ids := w.held("one:refs/heads/kagent/one", "HEAD:refs/heads/kagent/two")
	if len(ids) != 2 || e.change(ids[0]).HeadSHA != one || e.change(ids[1]).HeadSHA != two {
		t.Fatalf("changes %v", ids)
	}
	e.untouched(before, one, two)
	stop := e.run()
	defer stop()
	e.approve(ids[0])
	e.wait(ids[0], contract.ChangePushed)
	if e.forge.has(app, two) || e.forge.ref(app, "refs/heads/kagent/two") != "" {
		t.Fatal("the other change reached the forge with the approved one")
	}
}

// Objects of a held push are not served to anybody, however they are asked for.
func TestFetch_NeverServesWhatIsHeld(t *testing.T) {
	e := newEnv(t, nil)
	w := e.clone("implementor", "s1")
	sha := w.commit("secret plan", map[string]string{"plan": "x\n"})
	id := w.held("HEAD:refs/heads/kagent/plan")[0]
	for _, v := range protocols {
		other := e.clone("reviewer", "s2", "protocol.version", v)
		for _, ref := range []string{sha, "refs/held/" + id, "refs/heads/kagent/plan"} {
			if out, err := other.git("fetch", "origin", ref); err == nil {
				t.Errorf("protocol v%s: %s was served:\n%s", v, ref, out)
			}
		}
		if out := other.ok("ls-remote", "origin"); strings.Contains(out, "held") || strings.Contains(out, sha) {
			t.Errorf("protocol v%s: the held ref is advertised:\n%s", v, out)
		}
	}
	if out, err := w.git("push", "origin", "HEAD:refs/held/"+id); err == nil || strings.Contains(out, "change") {
		t.Errorf("a push to the held refs: %v\n%s", err, out)
	}
}

func TestPush_TheSameHeadAgainIsTheSameChange(t *testing.T) {
	e := newEnv(t, nil)
	w := e.clone("implementor", "s1")
	w.commit("one", map[string]string{"one": "1\n"})
	first := w.held("HEAD:refs/heads/kagent/one")
	if again := w.held("HEAD:refs/heads/kagent/one"); again[0] != first[0] {
		t.Fatalf("the same push made change %s after %s", again[0], first[0])
	}
}

func TestPush_ANewerPushReplacesTheWaitingOne(t *testing.T) {
	e := newEnv(t, nil)
	w := e.clone("implementor", "s1")
	w.commit("one", map[string]string{"one": "1\n"})
	first := w.held("HEAD:refs/heads/kagent/one")[0]
	w.ok("commit", "-q", "--amend", "-m", "one, better")
	second := w.held("HEAD:refs/heads/kagent/one")[0]
	old, now := e.change(first), e.change(second)
	if old.State != contract.ChangeSuperseded || now.State != contract.ChangePending || now.Version != 2 || now.Force {
		t.Fatalf("old %+v\nnew %+v", old, now)
	}
	a, err := e.approvals.ApprovalGet(t.Context(), contract.ApprovalIDIn{ID: old.ApprovalID})
	if err != nil || a.State != contract.ApprovalSuperseded {
		t.Fatalf("old approval %+v, %v", a, err)
	}
}

func TestOnlyConfiguredRepositoriesExist(t *testing.T) {
	e := newEnv(t, nil)
	e.forge.create("example-owner/private")
	get := func(path, agent string) int {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.srv.URL+path, nil)
		req.Header.Set("X-Test-Agent", agent)
		req.Header.Set("X-Test-Session", "s1")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		_, _ = io.Copy(io.Discard, res.Body)
		return res.StatusCode
	}
	host := strings.TrimPrefix(e.forge.srv.URL, "https://")
	const q = "/info/refs?service=git-upload-pack"
	for path, want := range map[string]int{
		"/" + host + "/" + app + q:                                       200,
		"/" + host + "/" + app + ".git" + q:                              200,
		"/" + host + "/example-owner/private" + q:                        404,
		"/" + host + "/" + app + "/../private" + q:                       404,
		"/" + host + "/example-owner%2fapp-a" + q:                        404,
		"/" + host + "/" + app + "/info/refs":                            404,
		"/" + host + "/" + app + "/info/refs?service=git-upload-archive": 404,
		"/" + host + "/" + app + "/HEAD":                                 404,
		"/" + host + "/" + app + "/objects/info/packs":                   404,
		"/example.com/" + app + q:                                        404,
		"/":                                                              404,
	} {
		if got := get(path, "implementor"); got != want {
			t.Errorf("%s: %d, want %d", path, got, want)
		}
	}
	if got := get("/"+host+"/"+app+q, ""); got != 401 {
		t.Errorf("without an identity: %d, want 401", got)
	}
	e.repos.list = append(e.repos.list, e.repository("twice", app+".git"))
	if got := get("/"+host+"/"+app+q, "implementor"); got != 503 {
		t.Errorf("two objects for one repository: %d, want 503", got)
	}
}

func TestPush_ForbiddenRefs(t *testing.T) {
	e := newEnv(t, nil)
	allow := v1alpha1.GateAllow
	refuse := v1alpha1.GateRefuse
	e.repos.edit(func(r *v1alpha1.Repository) {
		r.Spec.Gate = []v1alpha1.GateRule{{Refs: []string{"refs/heads/frozen/*"}, Action: &refuse}, {Refs: []string{"*"}, Action: &allow}}
	})
	e.upstream.ok("push", "-q", "origin", "main:refs/heads/trunk", "main:refs/heads/old")
	e.forge.git(app, "symbolic-ref", "HEAD", "refs/heads/trunk")
	before := e.forge.refs(app)
	w := e.clone("implementor", "s1")
	sha := w.commit("bad", map[string]string{"bad": "1\n"})
	w.ok("tag", "v2")
	w.ok("branch", "rewritten", "HEAD~1")
	for ref, want := range map[string]string{
		"HEAD:refs/heads/trunk":        "default branch",
		"HEAD:refs/heads/main":         "default branch",
		"HEAD:refs/heads/master":       "default branch",
		"v2":                           "only branches",
		":refs/heads/old":              "deleting",
		"HEAD:refs/notes/x":            "only branches",
		"HEAD:refs/pull/1/head":        "only branches",
		"HEAD:refs/replace/" + sha:     "only branches",
		"HEAD:refs/heads/-x":           "name",
		"HEAD:refs/heads/a/-x":         "name",
		"HEAD:refs/heads/caf\u00e9":    "name",
		"HEAD:refs/heads/a;id":         "name",
		"HEAD:refs/heads/a$(id)":       "name",
		"HEAD:refs/heads/a\u202eb":     "name",
		"HEAD:refs/heads/frozen/a":     "rule",
		"HEAD:refs/heads/HEAD":         "name",
		"HEAD:refs/heads/refs/heads/x": "name",
	} {
		out, err := w.git("push", "origin", ref)
		if err == nil || !strings.Contains(out, "remote rejected") || !strings.Contains(out, want) || strings.Contains(out, "held") {
			t.Errorf("%s: %v, want a refusal with %q:\n%s", ref, err, want, out)
		}
	}
	e.untouched(before, sha)
	if n := e.count("SELECT count(*) FROM changes"); n != 0 {
		t.Errorf("%d changes were stored", n)
	}
}

func TestPush_ForceIsRefusedWithAClearText(t *testing.T) {
	e := newEnv(t, nil)
	w := e.clone("implementor", "s1")
	w.commit("one", map[string]string{"one": "1\n"})
	w.ok("push", "-q", e.forge.root+"/"+app, "HEAD:refs/heads/kagent/one")
	w.ok("fetch", "-q", "origin")
	before := e.forge.refs(app)
	w.ok("commit", "-q", "--amend", "-m", "rewritten")
	out, err := w.git("push", "--force", "origin", "HEAD:refs/heads/kagent/one")
	if err == nil || !strings.Contains(out, "force push") || strings.Contains(out, "held") {
		t.Fatalf("force push: %v\n%s", err, out)
	}
	e.untouched(before, w.ok("rev-parse", "HEAD"))
}

// A branch that moved on the forge after the agent fetched it.
func TestPush_ABranchThatMovedAsksForAMerge(t *testing.T) {
	e := newEnv(t, nil)
	e.upstream.ok("push", "-q", "origin", "main:refs/heads/kagent/one")
	w := e.clone("implementor", "s1")
	w.ok("checkout", "-q", "kagent/one")
	e.upstream.commit("meanwhile", map[string]string{"m": "m\n"})
	e.upstream.ok("push", "-q", "origin", "main:refs/heads/kagent/one")
	before := e.forge.refs(app)
	sha := w.commit("mine", map[string]string{"mine": "1\n"})
	if out, err := w.git("push", "origin", "kagent/one"); err == nil || !strings.Contains(out, "fetch first") {
		t.Fatalf("push on a moved branch: %v\n%s", err, out)
	}
	e.untouched(before, sha)
	w.ok("pull", "-q", "--no-rebase", "--no-edit", "origin", "kagent/one")
	id := w.held("kagent/one")[0]
	c := e.change(id)
	if len(c.Commits) != 2 || len(c.Files) != 1 || c.Files[0].Path != "mine" || c.UpstreamSHA != e.forge.ref(app, "refs/heads/kagent/one") {
		t.Fatalf("after the merge: %+v", c)
	}
}

func TestPush_LFSIsRefusedWithAClearText(t *testing.T) {
	e := newEnv(t, nil)
	before := e.forge.refs(app)
	w := e.clone("implementor", "s1")
	pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat("a", 64) + "\nsize 12\n"
	w.commit("big file", map[string]string{"model.bin": pointer})
	sha := w.commit("without it", map[string]string{"model.bin": "small\n"})
	out, err := w.git("push", "origin", "HEAD:refs/heads/kagent/lfs")
	if err == nil || !strings.Contains(out, "LFS") || strings.Contains(out, "held") {
		t.Fatalf("LFS push: %v\n%s", err, out)
	}
	e.untouched(before, sha)
}

func TestRules_FirstMatchDecides(t *testing.T) {
	e := newEnv(t, nil)
	allow, hold := v1alpha1.GateAllow, v1alpha1.GateHold
	e.repos.edit(func(r *v1alpha1.Repository) {
		r.Spec.Gate = []v1alpha1.GateRule{
			{Refs: []string{"refs/heads/kagent/careful*"}, Action: &hold},
			{Refs: []string{"refs/heads/kagent/*"}, RequesterAgents: []string{"kagent/implementor"}, Action: &allow},
			{Refs: []string{"refs/heads/unset"}},
		}
	})
	w := e.clone("implementor", "s1")
	sha := w.commit("one", map[string]string{"one": "1\n"})
	w.held("HEAD:refs/heads/kagent/careful/x")
	w.held("HEAD:refs/heads/unset")
	w.held("HEAD:refs/heads/other") // no rule
	if n := e.forge.pushCount(); n != 0 {
		t.Fatalf("%d pushes before the exception", n)
	}
	// The exception pushes at once, and git says so.
	if out, err := w.git("push", "origin", "HEAD:refs/heads/kagent/fast/x"); err != nil {
		t.Fatalf("allowed push: %v\n%s", err, out)
	}
	if got := e.forge.ref(app, "refs/heads/kagent/fast/x"); got != sha {
		t.Fatalf("the forge has %q, want %s", got, sha)
	}
	list, err := e.gate.ChangeList(person(t.Context()), contract.ChangeListIn{State: contract.ChangePushed})
	if err != nil || len(list.Items) != 1 || list.Items[0].ApprovalID != "" || list.Items[0].SessionID != "s1" {
		t.Fatalf("the exception is not on record: %+v, %v", list, err)
	}
	if got := e.sessions.all(); len(got) != 0 {
		t.Fatalf("the agent got its answer already, and a message too: %v", got)
	}
	// Another agent does not have it, also not one with the same name elsewhere.
	e.clone("researcher", "s2").held("HEAD~0:refs/heads/kagent/fast/y")
	e.clone("implementor", "s3", "http.extraHeader", "X-Test-Namespace: other").held("HEAD~0:refs/heads/kagent/fast/z")
	e.repos.edit(func(r *v1alpha1.Repository) {
		r.Spec.Gate = []v1alpha1.GateRule{{Refs: []string{"*"}, RequesterAgents: []string{"implementor"}, Action: &allow}}
	})
	w.held("HEAD:refs/heads/kagent/bare") // a bare name is nobody
}

// Without a write credential nothing leaves and nothing waits.
func TestPush_RepositoryWithoutAWriteCredential(t *testing.T) {
	e := newEnv(t, nil)
	w := e.clone("implementor", "s1")
	w.commit("one", map[string]string{"one": "1\n"})
	e.repos.edit(func(r *v1alpha1.Repository) { r.Spec.WriteCredentialRef = nil })
	out, err := w.git("push", "origin", "HEAD:refs/heads/kagent/one")
	if err == nil || !strings.Contains(out, "read only") {
		t.Fatalf("push: %v\n%s", err, out)
	}
}

func (e *env) count(sql string, args ...any) (n int) {
	e.t.Helper()
	if err := e.pool.QueryRow(e.t.Context(), sql, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// The setting of the service is stronger than an exception of a repository.
func TestPush_OutsideOfTheAllowedRefs(t *testing.T) {
	e := newEnv(t, func(o *gitgate.Options) { o.AllowedRefs = []string{"refs/heads/kagent/*", "refs/tags/*"} })
	allow := v1alpha1.GateAllow
	e.repos.edit(func(r *v1alpha1.Repository) {
		r.Spec.Gate = []v1alpha1.GateRule{{Refs: []string{"*"}, Action: &allow}}
	})
	before := e.forge.refs(app)
	w := e.clone("implementor", "s1")
	sha := w.commit("one", map[string]string{"one": "1\n"})
	for _, ref := range []string{"refs/heads/other", "refs/tags/v1"} {
		if out, err := w.git("push", "origin", "HEAD:"+ref); err == nil || !strings.Contains(out, "remote rejected") {
			t.Errorf("%s: %v\n%s", ref, err, out)
		}
	}
	e.untouched(before, sha)
}

func TestRules_AnExceptionThatTheForgeRefuses(t *testing.T) {
	e := newEnv(t, nil)
	allow := v1alpha1.GateAllow
	e.repos.edit(func(r *v1alpha1.Repository) {
		r.Spec.Gate = []v1alpha1.GateRule{{Refs: []string{"refs/heads/kagent/*"}, Action: &allow}}
	})
	e.forge.git(app, "config", "transfer.hideRefs", "refs/heads/kagent/secret")
	w := e.clone("implementor", "s1")
	w.commit("one", map[string]string{"one": "1\n"})
	out, err := w.git("push", "origin", "HEAD:refs/heads/kagent/secret")
	if err == nil || !strings.Contains(out, "the forge refused it: (deny updating a hidden ref)") {
		t.Fatalf("%v\n%s", err, out)
	}
	if n := e.count("SELECT count(*) FROM approvals"); n != 0 {
		t.Fatalf("%d approvals for an exception", n)
	}
}

// A waiting change belongs to the session that pushed it.
func TestPush_AnotherSessionDoesNotReplaceAWaitingChange(t *testing.T) {
	e := newEnv(t, nil)
	allow := v1alpha1.GateAllow
	e.repos.edit(func(r *v1alpha1.Repository) {
		r.Spec.Gate = []v1alpha1.GateRule{{Refs: []string{"*"}, RequesterAgents: []string{"kagent/trusted"}, Action: &allow}}
	})
	before := e.forge.refs(app)
	w, id, sha := heldOne(e)
	for name, agent := range map[string]*work{
		"same agent": e.clone("implementor", "s2"), "other agent": e.clone("reviewer", "s3"), "an agent that needs no approval": e.clone("trusted", "s4"),
		"same name elsewhere": e.clone("implementor", "s5", "http.extraHeader", "X-Test-Namespace: other"),
	} {
		agent.ok("fetch", "-q", w.dir, "HEAD")
		for _, what := range []string{"the same commit", "a newer one"} {
			if what == "a newer one" {
				agent.ok("reset", "-q", "--hard", "FETCH_HEAD")
				agent.commit("mine", map[string]string{"mine": name})
			} else {
				agent.ok("reset", "-q", "--hard", sha)
			}
			out, err := agent.git("push", "origin", "HEAD:"+branch)
			if err == nil || !strings.Contains(out, "waiting for approval") || strings.Contains(out, "change "+id) != (name == "same agent") {
				t.Errorf("%s, %s: %v\n%s", name, what, err, out)
			}
		}
	}
	if c := e.change(id); c.State != contract.ChangePending || c.HeadSHA != sha || e.count("SELECT count(*) FROM changes") != 1 {
		t.Errorf("the waiting change: %+v", c)
	}
	e.untouched(before, sha)
}
