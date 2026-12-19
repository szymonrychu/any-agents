package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/forgecalls"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/kube"
)

const gib = int64(1) << 30

var hookSecret = strings.Repeat("dev-only-", 4)

func demoAgents(fake *fakekagent.Server) {
	fake.AddWorker(&ateapi.Worker{
		Metadata: &ateapi.ResourceMetadata{Name: "w1"}, WorkerNamespace: "ate-system", WorkerPool: "default", WorkerPod: "w1-pod", NodeName: "n1",
		Status: &ateapi.WorkerStatus{
			State: ateapi.WorkerState_WORKER_STATE_ACTIVE, RegisteredEpoch: 1,
			Capacity:       &ateapi.WorkerResources{CpuMillicores: 16000, MemoryBytes: 32 * gib, Actors: 16},
			Allocated:      &ateapi.WorkerResources{},
			SandboxClasses: []*ateapi.WorkerSandboxClass{{SandboxClass: "microvm", DefaultRuntime: &ateapi.WorkerSandboxRuntime{}}},
		},
	})
	fake.AddActorTemplate(&ateapi.ActorTemplate{
		Metadata:  &ateapi.ResourceMetadata{Atespace: "agents", Name: "dev"},
		Resources: &ateapi.ResourceRequirements{Limits: &ateapi.Resources{CpuMillicores: 500, MemoryBytes: gib}},
	})
	for name, what := range map[string]string{"reviewer": "Reviews pull requests", "implementor": "Writes the code", "chat": "Answers questions"} {
		fake.AddAgent(kagent.AgentRef{Namespace: "agents", Name: name}, what, true)
	}
	fake.OnTurn(script)
}

// script plays an agent; a word of the prompt picks the part.
func script(tn fakekagent.Turn) {
	has := func(word string) bool { return strings.Contains(tn.Text, word) }
	tn.Think("I look at the repository first.")
	tn.ToolCall("c1", "bash", map[string]any{"command": "git log --oneline -3"})
	tn.ToolResult("c1", "bash", "a1b2c3d Add the queue lease\n9f8e7d6 Fix the retry\n")
	switch {
	case has("fail"):
		tn.Say("The build does not start.")
		tn.Fail("the sandbox ran out of memory")
		return
	case has("which"):
		if _, err := tn.Ask(fakekagent.Question{Text: "Which branch do you mean?", Choices: []string{"main", "release"}}); err != nil {
			return
		}
	case has("deploy"):
		if _, err := tn.AskApproval("bash"); err != nil {
			return
		}
	case has("long"):
		tn.Say("This takes a while. I run the whole test suite now.")
		tn.ToolCall("c2", "bash", map[string]any{"command": "make test"})
		tn.Hang()
		return
	}
	tn.Say("Done. **Two files** changed:\n\n- `queue/lease.go`\n- `queue/lease_test.go`\n\n```go\nfunc (l *Lease) Renew() error\n```\n")
	tn.Finish()
}

type demo struct {
	base, hooks, ns string
	kube            *rest.Config
	gate            *gate
	forge           *forgecalls.Service
}

func (d demo) fill(ctx context.Context) error {
	if err := d.objects(ctx); err != nil {
		return err
	}
	ids := map[string]string{}
	for _, r := range []struct{ key, agent, prompt, state string }{
		{"done", "chat", "Explain how the queue lease works", "succeeded"},
		{"failed", "chat", "Build the image; it will fail", "failed"},
		{"question", "chat", "Rebase the branch, which one is up to you to ask", "waiting_input"},
		{"approval", "chat", "Prepare the deploy of the new version", "waiting_approval"},
		{"running", "implementor", "Run the long test suite", "running"},
		{"queued", "implementor", "Fix the flaky test", "queued"},
		{"cancelled", "implementor", "Update the dependencies", "queued"},
	} {
		run, err := d.call(ctx, "POST", "/runs", map[string]any{"agent": map[string]any{"namespace": "agents", "name": r.agent}, "prompt": r.prompt, "project": "demo"})
		if err != nil {
			return err
		}
		ids[r.key], _ = run["id"].(string)
		if err := d.until(ctx, r.key+" to be "+r.state, func() bool {
			got, err := d.call(ctx, "GET", "/runs/"+ids[r.key], nil)
			now, _ := got["run"].(map[string]any)
			return err == nil && now["state"] == r.state
		}); err != nil {
			return err
		}
	}
	if _, err := d.call(ctx, "POST", "/runs/"+ids["cancelled"]+"/cancel", map[string]any{}); err != nil {
		return err
	}
	if err := d.deliveries(ctx); err != nil {
		return err
	}
	done, err := d.call(ctx, "GET", "/runs/"+ids["done"], nil)
	if err != nil {
		return err
	}
	session, _ := done["run"].(map[string]any)["session_id"].(string)
	if err := d.gate.push(session); err != nil {
		return err
	}
	if err := d.forgeCalls(ctx); err != nil {
		return err
	}
	if err := d.gate.pushForced(session); err != nil {
		return err
	}
	return d.until(ctx, "the sessions", func() bool {
		got, err := d.call(ctx, "GET", "/sessions", nil)
		items, _ := got["items"].([]any)
		return err == nil && len(items) >= 5
	})
}

func (d demo) call(ctx context.Context, method, path string, in any) (map[string]any, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, d.base+"/api/v1"+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if in == nil {
		req.Body = http.NoBody
		req.ContentLength = 0
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s %s = %d %v", method, path, resp.StatusCode, out["error"])
	}
	return out, nil
}

func (d demo) until(ctx context.Context, what string, ok func() bool) error {
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); {
		if ok() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return fmt.Errorf("timed out waiting for %s", what)
}

func file(parts ...string) ([]byte, error) {
	_, here, _, _ := runtime.Caller(0)
	return os.ReadFile(filepath.Join(append([]string{filepath.Dir(here), "..", ".."}, parts...)...))
}

func (d demo) objects(ctx context.Context) error {
	dyn, err := dynamic.NewForConfig(d.kube)
	if err != nil {
		return err
	}
	create := func(group, version, plural string, o map[string]any) error {
		gvr := schema.GroupVersionResource{Group: group, Version: version, Resource: plural}
		_, err := dyn.Resource(gvr).Namespace(d.ns).Create(ctx, &unstructured.Unstructured{Object: o}, metav1.CreateOptions{})
		return err
	}
	exposed := map[string]any{kube.LabelExposed: kube.LabelExposedValue}
	if err := create("", "v1", "secrets", map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": "github-webhook", "labels": exposed},
		"stringData": map[string]any{"WEBHOOK_SECRET": hookSecret}}); err != nil {
		return err
	}
	if err := create("", "v1", "secrets", map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": "forge", "labels": exposed},
		"stringData": map[string]any{"read": d.gate.forge.Read, "write": d.gate.forge.Write}}); err != nil {
		return err
	}
	for _, e := range []struct{ plural, file string }{{"runpolicies", "runpolicy-reviewer.yaml"}, {"runpolicies", "runpolicy-implementor.yaml"},
		{"webhooks", "webhook-github.yaml"}, {"schedules", "schedule-nightly.yaml"}, {"repositories", "repository-app-a.yaml"}} {
		raw, err := file("api", "v1alpha1", "examples", e.file)
		if err != nil {
			return err
		}
		var o map[string]any
		if err := yaml.Unmarshal(raw, &o); err != nil {
			return err
		}
		if e.file == "runpolicy-implementor.yaml" { // one at a time, so that a run waits in the queue
			o["spec"].(map[string]any)["concurrency"] = map[string]any{"perAgent": int64(1)}
		}
		if e.plural == "repositories" {
			spec := o["spec"].(map[string]any)
			spec["url"], spec["agents"] = d.gate.forge.URL+"/"+repository, []any{"agents/chat"}
			spec["readCredentialRef"], spec["writeCredentialRef"] = map[string]any{"name": "forge", "key": "read"}, map[string]any{"name": "forge", "key": "write"}
			spec["gate"] = []any{map[string]any{"refs": []any{"refs/heads/agent/forced"}, "action": "Allow", "forcePush": "Ask"}}
		}
		if err := create(v1alpha1.GroupVersion.Group, v1alpha1.GroupVersion.Version, e.plural, o); err != nil {
			return fmt.Errorf("%s: %w", e.file, err)
		}
	}
	return nil
}

func (d demo) deliveries(ctx context.Context) error {
	for _, e := range []struct{ event, file string }{{"pull_request", "github_pull_request.json"}, {"issue_comment", "github_issue_comment.json"},
		{"pull_request_review_comment", "github_pull_request_review_comment.json"}} {
		body, err := file("internal", "webhook", "testdata", e.file)
		if err != nil {
			return err
		}
		mac := hmac.New(sha256.New, []byte(hookSecret))
		mac.Write(body)
		id := uuid.NewString()
		var last int
		if err := d.until(ctx, "the delivery "+e.event, func() bool {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.hooks+"/hooks/github", bytes.NewReader(body))
			if err != nil {
				return false
			}
			for k, v := range map[string]string{"Content-Type": "application/json", "X-GitHub-Event": e.event, "X-GitHub-Delivery": id,
				"X-Hub-Signature-256": "sha256=" + hex.EncodeToString(mac.Sum(nil))} {
				req.Header.Set(k, v)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return false
			}
			_ = resp.Body.Close()
			last = resp.StatusCode
			return last/100 == 2
		}); err != nil {
			return fmt.Errorf("%w (last answer %d)", err, last)
		}
	}
	return nil
}

// forgeCalls is what the tool proxy asks when an agent merges a pull request and opens a new one: both are held.
func (d demo) forgeCalls(ctx context.Context) error {
	for _, r := range []forgecalls.Request{
		{Agent: "agents/chat", Server: "github", Tool: "merge_pull_request", Arguments: json.RawMessage(`{"owner":"example-owner","repo":"app-a","pullNumber":7,"expectedHeadSha":"` + d.gate.forge.Git(repository, "rev-parse", "refs/pull/7/head") + `"}`)},
		{Agent: "agents/chat", Server: "github", Tool: "create_pull_request", Arguments: json.RawMessage(`{"owner":"example-owner","repo":"app-a","title":"Add metrics to the queue","head":"agent/add-metrics","base":"main","body":"Counts the runs of each state."}`)},
	} {
		if err := d.until(ctx, "the held call "+r.Tool, func() bool {
			a, err := d.forge.Check(ctx, r)
			if err != nil || a.Result != "held" {
				return false
			}
			got, err := d.call(ctx, "GET", "/approvals/"+a.ID, nil)
			return err == nil && got["change_id"] != nil && got["change_id"] != ""
		}); err != nil {
			return err
		}
	}
	return nil
}
