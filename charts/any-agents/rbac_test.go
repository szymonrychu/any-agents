package rbac_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	rbacv1 "k8s.io/api/rbac/v1"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"

	"github.com/szymonrychu/any-agents/internal/kube"
)

// rules is one rule with the object it comes from, for the messages.
type rules struct {
	from        string
	namespace   string
	clusterRole bool
	rules       []rbacv1.PolicyRule
}

const releaseNamespace = "any-agents"

var discoveryNamespaces = []string{releaseNamespace, "kagent"}

func load() ([]rules, error) {
	cmd := exec.Command("helm", "template", "any-agents", ".", "--namespace", releaseNamespace, "--show-only", "templates/rbac.yaml",
		"--set", "server.readableSecrets={github-webhook}", "--set", "gate.readableSecrets={forge-token}",
		"--set", "secretDiscovery.namespaces={"+strings.Join(discoveryNamespaces, ",")+"}")
	cmd.Env = append(os.Environ(), "HELM_PLUGINS=/nonexistent")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("helm template (mise install provides helm): %w: %s", err, stderr.String())
	}
	return parse("templates/rbac.yaml", raw)
}

func parse(file string, raw []byte) ([]rules, error) {
	dec := utilyaml.NewYAMLOrJSONDecoder(bytes.NewReader(raw), 4096)
	var out []rules
	for {
		var head struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace"`
			} `json:"metadata"`
			Rules []rbacv1.PolicyRule `json:"rules"`
		}
		if err := dec.Decode(&head); err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		switch head.Kind {
		case "Role", "ClusterRole":
			ns := head.Metadata.Namespace
			if ns == "" {
				ns = releaseNamespace
			}
			out = append(out, rules{from: file + " " + head.Kind + "/" + head.Metadata.Name, namespace: ns, clusterRole: head.Kind == "ClusterRole", rules: head.Rules})
		case "", "ServiceAccount", "RoleBinding", "ClusterRoleBinding":
		default:
			return nil, fmt.Errorf("%s: %s is not RBAC: templates/rbac.yaml holds nothing else", file, head.Kind)
		}
	}
}

var (
	forbiddenVerbs = []string{"*", "deletecollection", "impersonate", "escalate", "bind", "approve", "sign", "proxy"}
	writeVerbs     = []string{"create", "update", "patch", "delete"}
)

// check returns what a set of rules does that it must not: a wildcard, a list or watch of Secrets
// other than a list-only Role in one of the discovery namespaces, a kind that is not on the allow list, a verb that no feature needs.
func check(all []rules, discovery []string) []string {
	var bad []string
	crdNames := map[string]bool{}
	for _, k := range kube.Kinds {
		crdNames[k.CRDName()] = true
	}
	for _, r := range all {
		for i, rule := range r.rules {
			at := fmt.Sprintf("%s rule %d", r.from, i+1)
			for _, v := range rule.Verbs {
				if slices.Contains(forbiddenVerbs, v) {
					bad = append(bad, at+": verb "+v+" is not allowed")
				}
			}
			if len(rule.NonResourceURLs) > 0 {
				bad = append(bad, at+": non-resource URLs are not allowed")
			}
			for _, g := range rule.APIGroups {
				for _, res := range rule.Resources {
					if g == "*" || res == "*" || strings.HasSuffix(res, "/*") {
						bad = append(bad, at+": a wildcard in apiGroups or resources")
						continue
					}
					bad = append(bad, checkResource(at, r, discovery, g, res, rule, crdNames)...)
				}
			}
			if len(rule.APIGroups) == 0 || len(rule.Resources) == 0 {
				bad = append(bad, at+": a rule without apiGroups or resources")
			}
		}
	}
	return bad
}

func checkResource(at string, r rules, discovery []string, group, res string, rule rbacv1.PolicyRule, crdNames map[string]bool) []string {
	clusterRole := r.clusterRole
	var bad []string
	has := func(vs ...string) bool {
		for _, v := range rule.Verbs {
			if slices.Contains(vs, v) {
				return true
			}
		}
		return false
	}
	switch {
	case group == "" && res == kube.SecretsID && !clusterRole && len(rule.ResourceNames) == 0:
		if !slices.Equal(rule.Verbs, []string{"list"}) || !slices.Contains(discovery, r.namespace) {
			bad = append(bad, at+": Secrets without resourceNames may only be listed, with list alone, in a discovery namespace")
		}
	case group == "" && res == kube.SecretsID:
		if clusterRole || len(rule.ResourceNames) == 0 {
			bad = append(bad, at+": a Secret is readable by name in a Role only, never through a ClusterRole or without resourceNames")
		}
		for _, v := range rule.Verbs {
			if v != "get" {
				bad = append(bad, at+": secrets may be read with get only, not "+v)
			}
		}
	case group == "authentication.k8s.io" && res == "tokenreviews":
		if len(rule.Verbs) != 1 || rule.Verbs[0] != "create" || !clusterRole {
			bad = append(bad, at+": tokenreviews only with create, in a ClusterRole")
		}
	case group == "apiextensions.k8s.io" && res == "customresourcedefinitions":
		if len(rule.Verbs) != 1 || rule.Verbs[0] != "get" || len(rule.ResourceNames) == 0 {
			bad = append(bad, at+": customresourcedefinitions only with get and resourceNames")
		}
		for _, n := range rule.ResourceNames {
			if !crdNames[n] {
				bad = append(bad, at+": CRD "+n+" is not on the allow list")
			}
		}
	default:
		plural, status := strings.CutSuffix(res, "/status")
		plural, finalizers := strings.CutSuffix(plural, "/finalizers")
		status = status || finalizers
		var found *kube.Kind
		for i := range kube.Kinds {
			if kube.Kinds[i].Group == group && kube.Kinds[i].Plural() == plural {
				found = &kube.Kinds[i]
			}
		}
		switch {
		case found == nil:
			bad = append(bad, at+": "+group+"/"+res+" is not a kind of the allow list")
		case status && !found.Ours:
			bad = append(bad, at+": status of "+found.Kind+" is not ours to write")
		case status && has("create", "delete"):
			bad = append(bad, at+": status takes update and patch only")
		case has("watch") && !found.Ours:
			bad = append(bad, at+": only the four kinds of the console are watched, not "+found.Kind)
		case !found.Namespaced && !clusterRole:
			bad = append(bad, at+": "+found.Kind+" is cluster-scoped and cannot be in a Role")
		}
	}
	if len(rule.ResourceNames) > 0 && group != "apiextensions.k8s.io" && has(writeVerbs...) {
		bad = append(bad, at+": resourceNames on a write verb do nothing for create")
	}
	return bad
}

func TestTheManifestsHoldNoWildcardNoSecretListAndOnlyKindsOfTheAllowList(t *testing.T) {
	all, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("no Role or ClusterRole in templates/rbac.yaml")
	}
	if bad := check(all, discoveryNamespaces); len(bad) > 0 {
		t.Fatalf("the manifests are too wide:\n%s", strings.Join(bad, "\n"))
	}
	for _, ns := range discoveryNamespaces {
		if !slices.ContainsFunc(all, func(r rules) bool {
			return r.namespace == ns && !r.clusterRole && len(r.rules) == 1 && hasResource(r, "", "secrets") && slices.Equal(r.rules[0].Verbs, []string{"list"})
		}) {
			t.Errorf("no list-only Role for Secrets in discovery namespace %s", ns)
		}
	}
}

func TestRenderingADiscoveryNamespaceOutsideTheReleaseAndKagentNamespacesFails(t *testing.T) {
	cmd := exec.Command("helm", "template", "any-agents", ".", "--namespace", releaseNamespace, "--show-only", "templates/rbac.yaml",
		"--set", "secretDiscovery.namespaces={kube-system}")
	cmd.Env = append(os.Environ(), "HELM_PLUGINS=/nonexistent")
	if raw, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(raw), "neither the release namespace nor rbac.kagentNamespace") {
		t.Fatalf("kube-system was accepted: %v %s", err, raw)
	}
}

func TestTokenReviewsAreInTheManifestsOnlyWhenTheForgeOrDeliverCallIsOn(t *testing.T) {
	has := func(set ...string) bool {
		args := append([]string{"template", "any-agents", ".", "--namespace", "any-agents", "--show-only", "templates/rbac.yaml"}, set...)
		cmd := exec.Command("helm", args...)
		cmd.Env = append(os.Environ(), "HELM_PLUGINS=/nonexistent")
		raw, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		all, err := parse("templates/rbac.yaml", raw)
		if err != nil {
			t.Fatal(err)
		}
		if bad := check(all, nil); len(bad) > 0 {
			t.Fatalf("too wide: %v", bad)
		}
		return slices.ContainsFunc(all, func(r rules) bool { return hasResource(r, "authentication.k8s.io", "tokenreviews") })
	}
	if has() || !has("--set", "forge.serviceAccounts={proxy/mcp-login}") || !has("--set", "deliver.serviceAccounts={rag/any-messages}") {
		t.Error("tokenreviews must be there with the forge or the deliver call on, and only then")
	}
}

func TestEveryKindOfTheAllowListIsReachableAndSecretsAreReadOnly(t *testing.T) {
	all, err := load()
	if err != nil {
		t.Fatal(err)
	}
	reads := map[string]bool{}
	writes := map[string]bool{}
	secretsGet := false
	for _, r := range all {
		for _, rule := range r.rules {
			for _, g := range rule.APIGroups {
				for _, res := range rule.Resources {
					key := g + "/" + res
					if slices.Contains(rule.Verbs, "get") && slices.Contains(rule.Verbs, "list") {
						reads[key] = true
					}
					if slices.Contains(rule.Verbs, "update") && slices.Contains(rule.Verbs, "create") && slices.Contains(rule.Verbs, "delete") {
						writes[key] = true
					}
					if g == "" && res == "secrets" && slices.Contains(rule.Verbs, "get") {
						secretsGet = true
					}
				}
			}
		}
	}
	for _, k := range kube.Kinds {
		key := k.Group + "/" + k.Plural()
		if !reads[key] || !writes[key] {
			t.Errorf("%s is on the allow list but the manifests do not let the console read and write it (read %v, write %v)", key, reads[key], writes[key])
		}
		if k.Ours && !slices.ContainsFunc(all, func(r rules) bool { return hasResource(r, k.Group, k.Plural()+"/status") }) {
			t.Errorf("%s: the controllers cannot write its status", key)
		}
	}
	if !secretsGet {
		t.Error("nothing lets the console get a Secret: the signature of a webhook cannot be read")
	}
}

func hasResource(r rules, group, res string) bool {
	for _, rule := range r.rules {
		if slices.Contains(rule.APIGroups, group) && slices.Contains(rule.Resources, res) {
			return true
		}
	}
	return false
}

func TestTheCheckerRefusesWhatItMustRefuse(t *testing.T) {
	const prefix = "apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRole\nmetadata: {name: x}\nrules:\n"
	cases := map[string]string{
		"list secrets":                     "- {apiGroups: [''], resources: [secrets], verbs: [get, list], resourceNames: [x]}\n",
		"secrets without names":            "- {apiGroups: [''], resources: [secrets], verbs: [get]}\n",
		"secrets in a ClusterRole":         "- {apiGroups: [''], resources: [secrets], verbs: [get], resourceNames: [x]}\n",
		"watch secrets":                    "- {apiGroups: [''], resources: [secrets], verbs: [watch]}\n",
		"all verbs on secrets":             "- {apiGroups: [''], resources: [secrets], verbs: ['*']}\n",
		"write secrets":                    "- {apiGroups: [''], resources: [secrets], verbs: [get, update]}\n",
		"wildcard resources":               "- {apiGroups: [api.kagent.dev], resources: ['*'], verbs: [get]}\n",
		"wildcard group":                   "- {apiGroups: ['*'], resources: [agents], verbs: [get]}\n",
		"wildcard verb":                    "- {apiGroups: [api.kagent.dev], resources: [agents], verbs: ['*']}\n",
		"a kind off the list":              "- {apiGroups: [''], resources: [pods], verbs: [get]}\n",
		"deployments":                      "- {apiGroups: [apps], resources: [deployments], verbs: [get]}\n",
		"a kagent kind that is not listed": "- {apiGroups: [api.kagent.dev], resources: [sessions], verbs: [get]}\n",
		"status of a kagent kind":          "- {apiGroups: [api.kagent.dev], resources: [agents/status], verbs: [update]}\n",
		"watch a kagent kind":              "- {apiGroups: [api.kagent.dev], resources: [agents], verbs: [get, watch]}\n",
		"impersonate":                      "- {apiGroups: [api.kagent.dev], resources: [agents], verbs: [impersonate]}\n",
		"deletecollection":                 "- {apiGroups: [api.kagent.dev], resources: [agents], verbs: [deletecollection]}\n",
		"CRD list":                         "- {apiGroups: [apiextensions.k8s.io], resources: [customresourcedefinitions], verbs: [get, list]}\n",
		"CRD not on the list":              "- {apiGroups: [apiextensions.k8s.io], resources: [customresourcedefinitions], verbs: [get], resourceNames: [pods.example.com]}\n",
		"CRD without names":                "- {apiGroups: [apiextensions.k8s.io], resources: [customresourcedefinitions], verbs: [get]}\n",
		"non-resource url":                 "- {nonResourceURLs: ['/metrics'], verbs: [get]}\n",
	}
	for name, body := range cases {
		all, err := parse("case.yaml", []byte(prefix+body))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(check(all, discoveryNamespaces)) == 0 {
			t.Errorf("%s: the checker let it pass", name)
		}
	}
	const rolePrefix = "apiVersion: rbac.authorization.k8s.io/v1\nkind: Role\nmetadata: {name: x, namespace: %s}\nrules:\n"
	roleCases := map[string][2]string{
		"list with watch":                 {"kagent", "- {apiGroups: [''], resources: [secrets], verbs: [list, watch]}\n"},
		"list with a write verb":          {"kagent", "- {apiGroups: [''], resources: [secrets], verbs: [list, update]}\n"},
		"list with get":                   {"kagent", "- {apiGroups: [''], resources: [secrets], verbs: [list, get]}\n"},
		"list in a namespace off the set": {"elsewhere", "- {apiGroups: [''], resources: [secrets], verbs: [list]}\n"},
	}
	for name, c := range roleCases {
		all, err := parse("case.yaml", []byte(fmt.Sprintf(rolePrefix, c[0])+c[1]))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(check(all, discoveryNamespaces)) == 0 {
			t.Errorf("%s: the checker let it pass", name)
		}
	}
	// And a cluster-scoped kind cannot sit in a Role.
	all, err := parse("case.yaml", []byte("apiVersion: rbac.authorization.k8s.io/v1\nkind: Role\nmetadata: {name: x}\nrules:\n- {apiGroups: [ate.dev], resources: [sandboxconfigs], verbs: [get]}\n"))
	if err != nil || len(check(all, discoveryNamespaces)) == 0 {
		t.Errorf("a cluster-scoped kind in a Role passed: %v", err)
	}
	// What the service needs passes.
	good := "apiVersion: rbac.authorization.k8s.io/v1\nkind: Role\nmetadata: {name: s}\nrules:\n- {apiGroups: [''], resources: [secrets], verbs: [get], resourceNames: [x]}\n---\n" + prefix + "- {apiGroups: [api.kagent.dev], resources: [agents], verbs: [get, list, create, update, delete]}\n- {apiGroups: [console.szymonrychu.github.io], resources: [webhooks, webhooks/status], verbs: [get, list, watch, update]}\n"
	good += "---\n" + fmt.Sprintf(rolePrefix, "kagent") + "- {apiGroups: [''], resources: [secrets], verbs: [list]}\n"
	all, err = parse("good.yaml", []byte(good))
	if err != nil || len(check(all, discoveryNamespaces)) != 0 {
		t.Errorf("good rules were refused: %v %v", err, check(all, discoveryNamespaces))
	}
	if _, err := parse("pod.yaml", []byte("kind: Pod\nmetadata: {name: x}\n")); err == nil {
		t.Error("a Pod in the RBAC directory was not refused")
	}
}

func TestTheGateRoleHoldsOnlyRepositoriesAndItsNamedSecrets(t *testing.T) {
	all, err := load()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range all {
		if !strings.HasSuffix(r.from, "Role/any-agents-gate") {
			continue
		}
		found = true
		for _, rule := range r.rules {
			for _, res := range rule.Resources {
				if !slices.Contains([]string{"repositories", "repositories/status", "secrets"}, res) {
					t.Errorf("the gate role reaches %s", res)
				}
			}
		}
		if !hasResource(r, "console.szymonrychu.github.io", "repositories") || !hasResource(r, "console.szymonrychu.github.io", "repositories/status") {
			t.Error("the gate cannot read Repository objects or write their status")
		}
	}
	if !found {
		t.Fatal("no Role for the gate")
	}
}

func TestTheServerControllersRoleLeavesRepositoriesToTheGate(t *testing.T) {
	all, err := load()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range all {
		if !strings.HasSuffix(r.from, "Role/any-agents-controllers") {
			continue
		}
		found = true
		if hasResource(r, "console.szymonrychu.github.io", "repositories") || hasResource(r, "console.szymonrychu.github.io", "repositories/status") {
			t.Error("the server watches or writes the status of Repository objects: that is the gate's")
		}
	}
	if !found {
		t.Fatal("no controllers Role")
	}
}
