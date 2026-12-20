package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/internal/app"
	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/forgecalls"
	"github.com/szymonrychu/any-agents/internal/gatelink"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/gitgate/gittest"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

const repository = "example-owner/app-a"

var gateKey = strings.Repeat("dev-only-", 4)

// gate is the push gate in front of a forge in a temporary folder.
type gate struct {
	*app.GateProcess
	t     *tb
	fake  *fakekagent.Server
	forge *gittest.Forge
}

func startGate(ctx context.Context, t *tb, fake *fakekagent.Server, database, ns string, log *slog.Logger) (*gate, error) {
	forge := gittest.New(t)
	forge.Create(repository, map[string]string{"queue/lease.go": "package queue\n\ntype Lease struct{}\n", "assets/logo.txt": forge.LFS(oldLogo)})
	var env []string
	for k, v := range map[string]string{"DATABASE_URL": database, "KAGENT_URL": fake.URL, "NAMESPACE": ns, "AGENT_NAMESPACE": "agents", "METRICS_LISTEN": "",
		"GATE_LISTEN": "127.0.0.1:0", "GATE_INTERNAL_LISTEN": "127.0.0.1:0", "GATE_DIR": t.TempDir(), "GATE_CA": forge.CA, "GATE_KEY": gateKey, "PROJECTS": `{"default":{"title":"Default","repositories":{"github":["example-owner/*"]}}}`} {
		env = append(env, brand.EnvPrefix+k+"="+v)
	}
	cfg, err := config.Load(env, nil)
	if err != nil {
		return nil, err
	}
	g, err := app.NewGate(ctx, cfg, app.Options{Log: log, Kubernetes: kubetest.Config(t)})
	if err != nil {
		return nil, err
	}
	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := g.Run(run); err != nil {
			fmt.Fprintln(os.Stderr, "dev: the gate ended:", err)
		}
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		g.Close()
	})
	return &gate{GateProcess: g, t: t, fake: fake, forge: forge}, nil
}

// clone is a working copy of the repository through the gate, as the agent of session has it.
func (g *gate) clone(session string) *gittest.Work {
	w := gittest.NewWork(g.t, "http.extraHeader", "Authorization: Bearer "+g.token(session))
	w.OK("clone", "-q", "http://"+g.GitAddr().String()+"/"+strings.TrimPrefix(g.forge.URL, "https://")+"/"+repository, ".")
	return w
}

func (g *gate) token(session string) string {
	token := signintest.ActorJWT("actor/agents/"+session, map[string]any{"aud": []string{"kagent-agent-info", gatelink.Audience}, "exp": time.Now().Add(time.Hour).Unix()})
	g.fake.AddActorToken(token, "agents", "chat", "uid", session)
	return token
}

var (
	oldLogo = []byte("logo version one\n")
	newLogo = []byte("logo version two, a little longer\n")
)

func pointerOf(content []byte) string {
	return fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%x\nsize %d\n", sha256.Sum256(content), len(content))
}

// upload is what git-lfs does before a push: it asks the gate where to put the object, and puts it there.
func (g *gate) upload(session string, content []byte) error {
	sum := sha256.Sum256(content)
	oid := hex.EncodeToString(sum[:])
	endpoint := "http://" + g.GitAddr().String() + "/" + strings.TrimPrefix(g.forge.URL, "https://") + "/" + repository + ".git/info/lfs/objects/"
	call := func(method, url string, body io.Reader) (*http.Response, error) {
		req, err := http.NewRequest(method, url, body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+g.token(session))
		return http.DefaultClient.Do(req)
	}
	raw, _ := json.Marshal(map[string]any{"operation": "upload", "transfers": []string{"basic"}, "objects": []any{map[string]any{"oid": oid, "size": len(content)}}})
	res, err := call("POST", endpoint+"batch", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	var answer struct {
		Objects []struct {
			Actions map[string]struct{ Href string } `json:"actions"`
		} `json:"objects"`
	}
	if err := json.NewDecoder(res.Body).Decode(&answer); err != nil || len(answer.Objects) != 1 {
		return fmt.Errorf("the batch answer of the gate: %d %v", res.StatusCode, err)
	}
	put, err := call("PUT", answer.Objects[0].Actions["upload"].Href, bytes.NewReader(content))
	if err != nil {
		return err
	}
	_ = put.Body.Close()
	if put.StatusCode != http.StatusOK {
		return fmt.Errorf("the upload of the object: %d", put.StatusCode)
	}
	return nil
}

// push is what an agent does in its sandbox: it clones and pushes through the gate, which holds it.
func (g *gate) push(session string) error {
	w := g.clone(session)
	if err := g.upload(session, newLogo); err != nil {
		return err
	}
	w.OK("checkout", "-q", "-b", "agent/renew-the-lease")
	w.Commit("Renew the lease before it ends", map[string]string{
		"assets/logo.txt":          pointerOf(newLogo),
		"assets/shared.txt":        g.forge.LFS([]byte("a file that the forge has already\n")),
		"queue/lease.go":           "package queue\n\nimport \"time\"\n\ntype Lease struct{ until time.Time }\n\nfunc (l *Lease) Renew() { l.until = time.Now().Add(time.Minute) }\n",
		".github/workflows/ci.yml": "on: push\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: go test ./...\n",
		"deploy/settings.env":      "REGION=eu\nTOKEN=ghp_" + strings.Repeat("a1B2", 9) + "\n",
	})
	if out, err := w.Git("push", "origin", "agent/renew-the-lease"); err == nil || !strings.Contains(out, "held for approval") {
		return errors.New("the push was not held: " + out)
	}
	w.Commit("Renew the lease for a minute and a half", map[string]string{
		"queue/lease.go": "package queue\n\nimport \"time\"\n\ntype Lease struct{ until time.Time }\n\nfunc (l *Lease) Renew() { l.until = time.Now().Add(90 * time.Second) }\n",
	})
	if out, err := w.Git("push", "origin", "agent/renew-the-lease"); err == nil || !strings.Contains(out, "held for approval") {
		return errors.New("the second push was not held: " + out)
	}
	return nil
}

// proposals puts a pull request and a branch with changes on the forge, as an agent's work that waits to be merged or opened.
func (g *gate) proposals() {
	w := gittest.NewWork(g.t)
	w.OK("clone", "-q", g.forge.Dir(repository), ".")
	w.OK("checkout", "-q", "-b", "agent/add-metrics")
	w.Commit("Count the runs of each state", map[string]string{"queue/metrics.go": "package queue\n\nfunc Count(state string) int { return 0 }\n"})
	w.Commit("Export the count", map[string]string{"queue/lease.go": "package queue\n\ntype Lease struct{}\n\nfunc (Lease) Metrics() int { return Count(\"running\") }\n"})
	w.OK("push", "-q", g.forge.Dir(repository), "HEAD:refs/pull/7/head", "HEAD:refs/heads/agent/add-metrics")
}

// forgeHeads answers what the forge API would say about the pull request and the branch that proposals made.
type forgeHeads struct {
	forgecalls.Gate
	forge *gittest.Forge
}

func (h forgeHeads) ForgeHeadGet(_ context.Context, in gitgate.HeadIn) (gitgate.Head, error) {
	ref := "refs/heads/" + in.Branch
	if in.Number > 0 {
		ref = fmt.Sprintf("refs/pull/%d/head", in.Number)
	}
	return gitgate.Head{Found: true, SHA: h.forge.Git(in.Repository, "rev-parse", ref), Title: "Add metrics to the queue", Base: "main", Project: "default", Link: h.forge.URL + "/" + in.Repository + "/pull/7"}, nil
}

// pushForced leaves a force push that takes two commits off a branch, one that the agent pushed through
// the gate and one that a person pushed.
func (g *gate) pushForced(session string) error {
	w := g.clone(session)
	w.OK("checkout", "-q", "-b", "agent/forced")
	w.Commit("Count the renewals", map[string]string{"queue/metrics.go": "package queue\n\nvar Renewals int\n"})
	if out, err := w.Git("push", "origin", "agent/forced"); err != nil {
		return errors.New("the push of a rule that allows it did not pass: " + out)
	}
	tree := g.forge.Git(repository, "rev-parse", "refs/heads/agent/forced^{tree}")
	person := g.forge.Git(repository, "commit-tree", "-p", "refs/heads/agent/forced", "-m", "Hotfix the lease timeout", tree)
	g.forge.Git(repository, "update-ref", "refs/heads/agent/forced", person)
	w.OK("fetch", "-q", "origin")
	w.OK("reset", "-q", "--hard", "origin/main")
	w.Commit("Count the renewals per lease", map[string]string{"queue/metrics.go": "package queue\n\nvar RenewalsPerLease = map[string]int{}\n"})
	if out, err := w.Git("push", "--force", "origin", "agent/forced"); err == nil || !strings.Contains(out, "held for approval") {
		return errors.New("the force push was not held: " + out)
	}
	return nil
}
