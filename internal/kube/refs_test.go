package kube_test

import (
	"slices"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/internal/kube"
)

func fromYAML(t *testing.T, doc string) *unstructured.Unstructured {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal([]byte(doc), &m); err != nil {
		t.Fatal(err)
	}
	return &unstructured.Unstructured{Object: m}
}

func TestReferencesOfAnAgentAndATemplate(t *testing.T) {
	agent := fromYAML(t, `
apiVersion: api.kagent.dev/v1alpha3
kind: Agent
metadata: {name: implementor, namespace: kagent}
spec:
  harnessRef: {name: claude-code}
  template: {ref: {name: implementor}}
  egressPolicyRefs: [{name: github-git}, {name: mcp-implementor}]
`)
	got := kube.References("agents", agent, "kagent")
	want := []kube.Ref{
		{Kind: "agenttemplates", Namespace: "kagent", Name: "implementor"},
		{Kind: "egresspolicies", Namespace: "kagent", Name: "github-git"},
		{Kind: "egresspolicies", Namespace: "kagent", Name: "mcp-implementor"},
		{Kind: "harnesses", Namespace: "kagent", Name: "claude-code"},
	}
	if !sameRefs(got, want) {
		t.Fatalf("got %+v", got)
	}

	tpl := fromYAML(t, `
metadata: {name: implementor, namespace: kagent}
spec:
  modelConfig: {name: opus, namespace: other}
  tools:
  - mcp: {server: {kind: RemoteMCPServer, name: sdd}}
  - subAgent: {name: coder, description: d, templateRef: {name: coder}}
`)
	got = kube.References("agenttemplates", tpl, "kagent")
	want = []kube.Ref{
		{Kind: "modelconfigs", Namespace: "other", Name: "opus"},
		{Kind: "remotemcpservers", Namespace: "kagent", Name: "sdd"},
		{Kind: "agenttemplates", Namespace: "kagent", Name: "coder"},
	}
	if !sameRefs(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestReferencesToSecretsNameTheKeyAndNeverTheValue(t *testing.T) {
	mc := fromYAML(t, `
metadata: {name: opus, namespace: kagent}
spec: {apiKeySecret: anthropic, apiKeySecretKey: API_KEY}
`)
	got := kube.References("modelconfigs", mc, "kagent")
	if !sameRefs(got, []kube.Ref{{Kind: kube.SecretsID, Namespace: "kagent", Name: "anthropic", Key: "API_KEY"}}) {
		t.Fatalf("got %+v", got)
	}

	hook := fromYAML(t, `
metadata: {name: github, namespace: any-agents}
spec:
  signature: {type: github-hmac-sha256, secretRef: {name: github-webhook, key: WEBHOOK_SECRET}}
  rules:
  - {name: a, agent: reviewer, policyRef: {name: reviewer-limits}}
  - {name: b, agent: implementor}
`)
	got = kube.References("webhooks", hook, "kagent")
	want := []kube.Ref{
		{Kind: kube.SecretsID, Namespace: "any-agents", Name: "github-webhook", Key: "WEBHOOK_SECRET"},
		{Kind: "runpolicies", Namespace: "any-agents", Name: "reviewer-limits"},
		{Kind: "agents", Namespace: "kagent", Name: "reviewer"},
		{Kind: "agents", Namespace: "kagent", Name: "implementor"},
	}
	if !sameRefs(got, want) {
		t.Fatalf("got %+v", got)
	}

	mcp := fromYAML(t, `
metadata: {name: gitlab, namespace: kagent}
spec:
  headersFrom:
  - {name: X-A, value: plain}
  - {name: X-B, valueFrom: {type: Secret, name: tok, key: T}}
  - {name: X-C, valueFrom: {type: ConfigMap, name: cm, key: K}}
`)
	got = kube.References("remotemcpservers", mcp, "kagent")
	if !sameRefs(got, []kube.Ref{{Kind: kube.SecretsID, Namespace: "kagent", Name: "tok", Key: "T"}}) {
		t.Fatalf("got %+v", got)
	}
}

func TestReferencesIgnoreWhatIsNotAReference(t *testing.T) {
	hostile := fromYAML(t, `
metadata: {name: x, namespace: kagent}
spec:
  harnessRef: "a string"
  egressPolicyRefs: [1, {name: 7}, {}, "x"]
  template: {ref: {name: ""}}
`)
	if got := kube.References("agents", hostile, "kagent"); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
	if got := kube.References("nosuchkind", hostile, "kagent"); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestReferencesOfMatrixAndClusterKinds(t *testing.T) {
	mxc := fromYAML(t, `
metadata: {name: kagent-matrix-connector, namespace: kagent}
spec:
  defaultAgent: {namespace: kagent, name: owner-chat}
  agents: [{namespace: kagent, name: researcher}]
`)
	got := kube.References("matrixconnectors", mxc, "kagent")
	if !sameRefs(got, []kube.Ref{{Kind: "agents", Namespace: "kagent", Name: "owner-chat"}, {Kind: "agents", Namespace: "kagent", Name: "researcher"}}) {
		t.Fatalf("got %+v", got)
	}
	wp := fromYAML(t, `
metadata: {name: claude-code, namespace: kagent}
spec: {sandboxClasses: [{name: gvisor, configRef: {name: gvisor-default}}]}
`)
	got = kube.References("workerpools", wp, "kagent")
	if !sameRefs(got, []kube.Ref{{Kind: "sandboxconfigs", Name: "gvisor-default"}}) {
		t.Fatalf("got %+v", got)
	}
}

func sameRefs(a, b []kube.Ref) bool {
	key := func(r kube.Ref) string { return r.Kind + "|" + r.Namespace + "|" + r.Name + "|" + r.Key }
	var x, y []string
	for _, r := range a {
		x = append(x, key(r))
	}
	for _, r := range b {
		y = append(y, key(r))
	}
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}
