package app_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/internal/app"
	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
)

func TestMain(m *testing.M) {
	gitgate.HookMain()
	kubetest.Main(m)
}

var hookSecret = strings.Repeat("0123456789abcdef", 2)

type cluster struct {
	t   *testing.T
	dyn dynamic.Interface
	ns  string
}

func newCluster(t *testing.T) *cluster {
	return &cluster{t: t, dyn: dynamic.NewForConfigOrDie(kubetest.Config(t)), ns: kubetest.Namespace(t)}
}

func (c *cluster) create(group, version, plural string, o map[string]any) {
	c.t.Helper()
	_, err := c.dyn.Resource(schema.GroupVersionResource{Group: group, Version: version, Resource: plural}).Namespace(c.ns).
		Create(c.t.Context(), &unstructured.Unstructured{Object: o}, metav1.CreateOptions{})
	if err != nil {
		c.t.Fatal(err)
	}
}

func (c *cluster) example(plural, file, name string, change func(spec map[string]any)) {
	c.t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "v1alpha1", "examples", file))
	if err != nil {
		c.t.Fatal(err)
	}
	var o map[string]any
	if err := yaml.Unmarshal(raw, &o); err != nil {
		c.t.Fatal(err)
	}
	o["metadata"] = map[string]any{"name": name}
	change(o["spec"].(map[string]any))
	c.create("console.szymonrychu.github.io", "v1alpha1", plural, o)
}

func (c *cluster) hook() {
	c.create("", "v1", "secrets", map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": "github-webhook"},
		"stringData": map[string]any{"WEBHOOK_SECRET": hookSecret}})
	c.example("webhooks", "webhook-github.yaml", "github", func(spec map[string]any) {
		for _, r := range spec["rules"].([]any) {
			r.(map[string]any)["agent"] = "chat"
			delete(r.(map[string]any), "policyRef")
		}
	})
}

func (c *cluster) env() []string {
	return []string{brand.EnvPrefix + "NAMESPACE=" + c.ns, brand.EnvPrefix + "AGENT_NAMESPACE=agents", brand.EnvPrefix + "WEBHOOK_LISTEN=127.0.0.1:0"}
}

func (c *cluster) use(o *app.Options) { o.Kubernetes = kubetest.Config(c.t) }

func (r *replica) deliver(t *testing.T, id, secret string) int {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "webhook", "testdata", "github_issue_comment.json"))
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	req, _ := http.NewRequest("POST", "http://"+r.WebhookAddr().String()+"/hooks/github", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Event", "issue_comment")
	req.Header.Set("X-GitHub-Delivery", id)
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func (r *replica) runs(t *testing.T) []map[string]any {
	t.Helper()
	out := []map[string]any{}
	for _, i := range list(r.must(t, "GET", "/runs", nil), "items") {
		out = append(out, i.(map[string]any))
	}
	return out
}

func TestASignedDeliveryRunsOnceAndWaitsWhileEverythingIsPaused(t *testing.T) {
	c := newCluster(t)
	c.hook()
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Say("done"); tn.Finish() })
	env := append(c.env(), brand.EnvPrefix+"START_PAUSED=true")
	r := w.start(t, env, c.use)
	const id = "72d3162e-cc78-11e3-81ab-4c9367dc0958"
	eventually(t, "a signed delivery to be taken", func() bool { return r.deliver(t, id, hookSecret) == http.StatusAccepted })
	if code := r.deliver(t, id, strings.Repeat("x", 40)); code != http.StatusUnauthorized {
		t.Fatalf("a wrong signature = %d", code)
	}
	if code := r.deliver(t, id, hookSecret); code != http.StatusAccepted {
		t.Fatalf("the same delivery again = %d", code)
	}
	if got := r.runs(t); len(got) != 1 || str(got[0], "state") != "queued" && str(got[0], "state") != "held" {
		t.Fatalf("runs = %v", got)
	}
	eventually(t, "the run to say that everything is paused", func() bool {
		r.Clock.Advance(time.Minute)
		return str(r.runs(t)[0], "wait_reason", "code") == "paused"
	})
	if n := w.fake.CallCount("message/send") + w.fake.CallCount("SendMessage"); n != 0 {
		t.Fatalf("%d messages were sent while paused", n)
	}
	r.must(t, "POST", "/queue/resume", map[string]any{})
	run := r.waitRun(t, str(r.runs(t)[0], "id"), "succeeded")
	if str(run, "created_by", "subject") != "webhook:github" {
		t.Fatalf("created by %v", run["created_by"])
	}
	again := w.start(t, env, c.use)
	if q := again.must(t, "GET", "/queue", nil); len(list(q, "pauses")) != 0 {
		t.Fatalf("a second start paused again: %v", q)
	}
}

func TestFireTimesMissedWithoutALeaderRunOnceOrSayWhyNot(t *testing.T) {
	c := newCluster(t)
	for name, missed := range map[string]string{"again": "RunOnce", "never": "Skip"} {
		c.example("schedules", "schedule-nightly.yaml", name, func(spec map[string]any) {
			delete(spec, "policyRef")
			spec["agent"], spec["missed"], spec["schedule"] = "chat", missed, "0 9 * * *"
		})
	}
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Finish() })
	r := w.start(t, c.env(), c.use)
	eventually(t, "the schedules to be known", func() bool { return len(r.Controllers.Schedules()) == 2 })
	r.Clock.Advance(73 * time.Hour)
	for range 3 {
		if err := r.Schedules.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.runs(t); len(got) != 1 || str(got[0], "source_ref") != "again" {
		t.Fatalf("runs = %v", got)
	}
	var reason string
	if err := r.Pool.QueryRow(t.Context(), "SELECT reason FROM schedule_fires WHERE schedule = 'never' AND outcome = 'skipped'").Scan(&reason); err != nil || reason == "" {
		t.Fatalf("reason %q, err %v", reason, err)
	}
}

func TestTheRunPolicyOfTheClusterGoesOverTheConfiguredLimits(t *testing.T) {
	c := newCluster(t)
	c.example("runpolicies", "runpolicy-implementor.yaml", "default", func(spec map[string]any) {
		clear(spec)
		spec["maxAttempts"], spec["silentAfter"] = int64(7), "33m"
	})
	w := newWorld(t, 4)
	r := w.start(t, append(c.env(), brand.EnvPrefix+"LIMITS_SILENT=5m", brand.EnvPrefix+`LIMITS_AGENT={"agents/chat":1}`), c.use)
	eventually(t, "the policy to be in force", func() bool {
		p := r.Queue.Policy()
		return p.Recovery.MaxAttempts == 7 && p.Recovery.SilentAfter == 33*time.Minute && p.AgentLimits["agents/chat"] == 1
	})
}

func TestWithoutTheClusterTheRestWorks(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Finish() })
	r := w.start(t, []string{brand.EnvPrefix + "WEBHOOK_LISTEN=127.0.0.1:0"}, func(o *app.Options) { o.Kubernetes = &rest.Config{Host: "http://127.0.0.1:1"} })
	for _, path := range []string{"/resources/webhooks", "/webhooks", "/schedules"} {
		if code, out := r.call("GET", path, nil); code != http.StatusServiceUnavailable {
			t.Errorf("%s = %d %v", path, code, out)
		}
	}
	if code := r.deliver(t, "1", hookSecret); code != http.StatusServiceUnavailable {
		t.Errorf("a delivery nobody can check = %d", code)
	}
	if code := r.as(t, "", "GET", "/readyz", ""); code != 503 {
		t.Errorf("readyz = %d", code)
	}
	r.waitRun(t, createRun(t, r, "hello"), "succeeded")
}
