package v1alpha1_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	apiextensions "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	crdvalidation "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/validation"
	structuralschema "k8s.io/apiextensions-apiserver/pkg/apiserver/schema"
	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/cel"
	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/defaulting"
	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/listtype"
	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/pruning"
	apiservervalidation "k8s.io/apiextensions-apiserver/pkg/apiserver/validation"
	"k8s.io/apimachinery/pkg/util/json"
	"k8s.io/apimachinery/pkg/util/validation/field"
	celconfig "k8s.io/apiserver/pkg/apis/cel"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/brand"
)

// kindSchema is one generated CRD turned into what the API server validates
// with: the structural schema, defaulting, the OpenAPI validator, list
// semantics and the CEL rules. No cluster is involved.
type kindSchema struct {
	crd        *apiextensionsv1.CustomResourceDefinition
	structural *structuralschema.Structural
	validator  apiservervalidation.SchemaValidator
	cel        *cel.Validator
}

func loadKind(t *testing.T, plural string) *kindSchema {
	t.Helper()
	path := filepath.Join("..", "..", "charts", "any-agents", "files", "crds", brand.APIGroup+"_"+plural+".yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("generated CRD missing, run mise run generate:crds: %v", err)
	}
	crd := &apiextensionsv1.CustomResourceDefinition{}
	if err := yaml.UnmarshalStrict(raw, crd); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	if len(crd.Spec.Versions) != 1 || crd.Spec.Versions[0].Name != "v1alpha1" {
		t.Fatalf("%s: want exactly version v1alpha1", path)
	}
	internal := &apiextensions.CustomResourceDefinition{}
	if err := apiextensionsv1.Convert_v1_CustomResourceDefinition_To_apiextensions_CustomResourceDefinition(crd, internal, nil); err != nil {
		t.Fatal(err)
	}
	internal.Status.StoredVersions = []string{"v1alpha1"} // the API server sets it, not the manifest
	if errs := crdvalidation.ValidateCustomResourceDefinition(context.Background(), internal); len(errs) > 0 {
		t.Fatalf("%s is not an acceptable CRD: %v", path, errs)
	}
	props := internal.Spec.Validation.OpenAPIV3Schema // one version: the conversion hoists its schema
	structural, err := structuralschema.NewStructural(props)
	if err != nil {
		t.Fatal(err)
	}
	if errs := structuralschema.ValidateStructural(nil, structural); len(errs) > 0 {
		t.Fatalf("%s is not structural: %v", path, errs)
	}
	validator, _, err := apiservervalidation.NewSchemaValidator(props)
	if err != nil {
		t.Fatal(err)
	}
	return &kindSchema{crd: crd, structural: structural, validator: validator, cel: cel.NewValidator(structural, true, celconfig.PerCallLimit)}
}

// admit runs a manifest through defaulting and every validation the API server
// applies on create, and returns the defaulted object and the errors.
func (k *kindSchema) admit(t *testing.T, manifest string) (map[string]any, field.ErrorList) {
	t.Helper()
	jsonDoc, err := yaml.YAMLToJSON([]byte(manifest))
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(jsonDoc, &obj); err != nil {
		t.Fatal(err)
	}
	pruning.Prune(obj, k.structural, true)
	defaulting.Default(obj, k.structural)
	var errs field.ErrorList
	errs = append(errs, apiservervalidation.ValidateCustomResource(nil, obj, k.validator)...)
	errs = append(errs, listtype.ValidateListSetsAndMaps(nil, k.structural, obj)...)
	celErrs, _ := k.cel.Validate(context.Background(), nil, k.structural, obj, nil, celconfig.RuntimeCELCostBudget)
	errs = append(errs, celErrs...)
	return obj, errs
}

func (k *kindSchema) header() string {
	return "apiVersion: " + k.crd.Spec.Group + "/v1alpha1\nkind: " + k.crd.Spec.Names.Kind + "\nmetadata:\n  name: x\n"
}

type schemaCase struct {
	name string
	spec string // YAML of the spec, indented by two spaces
	want string // substring of the error; empty means the object must be valid
}

func runCases(t *testing.T, plural string, cases []schemaCase) {
	t.Helper()
	k := loadKind(t, plural)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, errs := k.admit(t, k.header()+"spec:\n"+c.spec)
			switch {
			case c.want == "" && len(errs) > 0:
				t.Fatalf("want valid, got %v", errs)
			case c.want != "" && len(errs) == 0:
				t.Fatalf("want an error containing %q, got none", c.want)
			case c.want != "" && !strings.Contains(errs.ToAggregate().Error(), c.want):
				t.Fatalf("want an error containing %q, got %v", c.want, errs)
			}
		})
	}
}

func TestCRDsCarryTheBrandGroupAndKinds(t *testing.T) {
	for plural, kind := range map[string]string{"webhooks": "Webhook", "schedules": "Schedule", "runpolicies": "RunPolicy", "repositories": "Repository"} {
		k := loadKind(t, plural)
		if k.crd.Spec.Group != brand.APIGroup || k.crd.Spec.Names.Kind != kind || k.crd.Spec.Scope != apiextensionsv1.NamespaceScoped {
			t.Errorf("%s: group %q kind %q scope %q", plural, k.crd.Spec.Group, k.crd.Spec.Names.Kind, k.crd.Spec.Scope)
		}
		v := k.crd.Spec.Versions[0]
		if !v.Served || !v.Storage || v.Subresources == nil || v.Subresources.Status == nil {
			t.Errorf("%s: want served, stored, with a status subresource", plural)
		}
		if len(v.AdditionalPrinterColumns) < 2 {
			t.Errorf("%s: want printer columns", plural)
		}
	}
}

func TestStatusHoldsObservedGenerationAndConditionsOnly(t *testing.T) {
	for _, plural := range []string{"webhooks", "schedules", "runpolicies", "repositories"} {
		status := loadKind(t, plural).structural.Properties["status"]
		var names []string
		for name := range status.Properties {
			names = append(names, name)
		}
		if len(names) != 2 || status.Properties["observedGeneration"].Type != "integer" || status.Properties["conditions"].Type != "array" {
			t.Errorf("%s: status properties %v", plural, names)
		}
	}
}

const webhookBase = `  provider: GitHub
  signature:
    type: github-hmac-sha256
    secretRef: {name: webhook-secrets, key: WEBHOOK_SECRET}
  repositories: [example-owner/app-a]
  senders: {logins: [example-owner]}
  authors: {logins: [example-owner]}
  rules:
  - name: reviewer
    events:
    - {name: pull_request, actions: [opened]}
    agent: reviewer
    prompt: "A delivery for you."
`

const genericBase = `  provider: Generic
  signature:
    type: hmac-sha256
    secretRef: {name: webhook-secrets, key: WEBHOOK_SECRET}
  generic: {eventName: alert}
  rules:
  - name: alert
    events:
    - {name: alert}
    agent: reviewer
    prompt: "An alert for you."
`

func TestWebhookSchema(t *testing.T) {
	// replace swaps one line of the base manifest for another.
	replace := func(old, new string) string {
		if !strings.Contains(webhookBase, old) {
			t.Fatalf("base has no %q", old)
		}
		return strings.Replace(webhookBase, old, new, 1)
	}
	runCases(t, "webhooks", []schemaCase{
		{name: "minimal GitHub webhook", spec: webhookBase},
		{name: "GitLab webhook with project ids and numeric authors", spec: strings.NewReplacer(
			"provider: GitHub", "provider: GitLab",
			"type: github-hmac-sha256", "type: gitlab-token",
			"repositories: [example-owner/app-a]", "projects: [{id: 2001, path: example-owner/gl-app-a}]",
			"authors: {logins: [example-owner]}", "authors: {ids: [1001]}",
			"{name: pull_request, actions: [opened]}", "{name: merge_request, actions: [opened]}",
		).Replace(webhookBase)},
		{name: "every rule filter", spec: webhookBase + `    baseBranches: [main]
    headBranches: ["kagent/*"]
    draft: false
    fork: false
    states: [open]
    reviewStates: [commented, changes_requested]
    excludeReviewStates: [approved]
    requireBody: true
    markers: {deny: ["<!-- kagent:"], except: ["<!-- kagent:reviewer:findings -->"]}
    textFields: [comment]
    textLimit: 1000
    grouping: {key: "{{.Provider}}/{{.Repository}}/{{.Number}}", window: 60s}
    policyRef: {name: reviewer}
`},
		{name: "provider is required", spec: replace("  provider: GitHub\n", ""), want: "provider"},
		{name: "provider is an enum", spec: replace("provider: GitHub", "provider: Gitea"), want: "provider"},
		{name: "signature type must fit the provider", spec: replace("github-hmac-sha256", "gitlab-token"), want: "signature type"},
		{name: "signature type is an enum", spec: replace("github-hmac-sha256", "plain"), want: "signature.type"},
		{name: "the secret reference needs a key", spec: replace("{name: webhook-secrets, key: WEBHOOK_SECRET}", "{name: webhook-secrets}"), want: "key"},
		{name: "GitHub needs repositories", spec: replace("  repositories: [example-owner/app-a]\n", ""), want: "repositories"},
		{name: "GitHub refuses project ids", spec: replace("repositories: [example-owner/app-a]", "repositories: [example-owner/app-a]\n  projects: [{id: 1}]"), want: "projects"},
		{name: "GitLab refuses repositories", spec: strings.NewReplacer("provider: GitHub", "provider: GitLab", "github-hmac-sha256", "gitlab-token").Replace(webhookBase), want: "projects"},
		{name: "Generic webhook", spec: genericBase},
		{name: "Generic needs its source", spec: strings.Replace(genericBase, "  generic: {eventName: alert}\n", "", 1), want: "generic"},
		{name: "Generic names its event once", spec: strings.Replace(genericBase, "{eventName: alert}", "{eventName: alert, eventHeader: X-Event}", 1), want: "generic"},
		{name: "Generic takes no repositories", spec: genericBase + "  repositories: [a/b]\n", want: "repositories"},
		{name: "Generic takes no senders", spec: genericBase + "  senders: {logins: [a]}\n", want: "senders"},
		{name: "a generic header is a header name", spec: strings.Replace(genericBase, "eventName: alert", "eventName: alert, signatureHeader: \"X Sig\"", 1), want: "signatureHeader"},
		{name: "a generic event name is safe text", spec: strings.Replace(genericBase, "{name: alert}", "{name: \"a b<\"}", 1), want: "name"},
		{name: "GitHub keeps no generic source", spec: replace("  rules:", "  generic: {eventName: alert}\n  rules:"), want: "generic"},
		{name: "a repository is owner/name", spec: replace("example-owner/app-a", "app-a"), want: "repositories"},
		{name: "repositories are a set", spec: replace("[example-owner/app-a]", "[a/b, a/b]"), want: "Duplicate"},
		{name: "senders need a login or an id", spec: replace("senders: {logins: [example-owner]}", "senders: {}"), want: "senders"},
		{name: "senders are required", spec: replace("  senders: {logins: [example-owner]}\n", ""), want: "senders"},
		{name: "authors are required", spec: replace("  authors: {logins: [example-owner]}\n", ""), want: "authors"},
		{name: "ids are positive", spec: replace("authors: {logins: [example-owner]}", "authors: {ids: [0]}"), want: "ids"},
		{name: "a rule needs events", spec: replace("    events:\n    - {name: pull_request, actions: [opened]}\n", "    events: []\n"), want: "events"},
		{name: "an event name is an enum", spec: replace("name: pull_request,", "name: push,"), want: "name"},
		{name: "an action is lower case", spec: replace("[opened]", "[Opened]"), want: "actions"},
		{name: "rules need at least one entry", spec: strings.Split(webhookBase, "  rules:")[0] + "  rules: []\n", want: "rules"},
		{name: "rule names are unique", spec: webhookBase + strings.SplitN(webhookBase, "  rules:\n", 2)[1], want: "Duplicate"},
		{name: "a rule needs an agent", spec: replace("    agent: reviewer\n", ""), want: "agent"},
		{name: "a rule needs a prompt", spec: replace("    prompt: \"A delivery for you.\"\n", ""), want: "prompt"},
		{name: "an agent name is a DNS label", spec: replace("agent: reviewer", "agent: Reviewer"), want: "agent"},
		{name: "text fields are an enum", spec: webhookBase + "    textFields: [diff]\n", want: "textFields"},
		{name: "the text limit has a floor", spec: webhookBase + "    textLimit: 5\n", want: "textLimit"},
		{name: "the text limit has a ceiling", spec: webhookBase + "    textLimit: 999999\n", want: "textLimit"},
		{name: "a review state is an enum", spec: webhookBase + "    reviewStates: [loved]\n", want: "reviewStates"},
		{name: "a state is an enum", spec: webhookBase + "    states: [opened]\n", want: "states"},
		{name: "a grouping window is a duration", spec: webhookBase + "    grouping: {window: soon}\n", want: "window"},
		{name: "a negative window is refused", spec: webhookBase + "    grouping: {window: -5s}\n", want: "window"},
		{name: "a policy reference needs a name", spec: webhookBase + "    policyRef: {}\n", want: "name"},
		{name: "two entries of one project id", spec: strings.NewReplacer("provider: GitHub", "provider: GitLab", "github-hmac-sha256", "gitlab-token",
			"repositories: [example-owner/app-a]", "projects: [{id: 1}, {id: 1, path: a/b}]").Replace(webhookBase), want: "Duplicate"},
		{name: "across repositories is a boolean", spec: webhookBase + "    grouping: {key: x, acrossRepositories: true}\n"},
		{name: "across repositories refuses text", spec: webhookBase + "    grouping: {key: x, acrossRepositories: sometimes}\n", want: "acrossRepositories"},
		{name: "enabled is a boolean", spec: webhookBase + "  enabled: maybe\n", want: "enabled"},
	})
}

func TestWebhookDefaults(t *testing.T) {
	k := loadKind(t, "webhooks")
	obj, errs := k.admit(t, k.header()+"spec:\n"+webhookBase)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	spec := obj["spec"].(map[string]any)
	if spec["enabled"] != true {
		t.Errorf("enabled defaults to %v, want true", spec["enabled"])
	}
	rule := spec["rules"].([]any)[0].(map[string]any)
	if rule["textLimit"] != int64(2000) {
		t.Errorf("textLimit defaults to %v, want 2000", rule["textLimit"])
	}
}

const scheduleBase = `  schedule: "0 9 * * 1-5"
  agent: reviewer
  prompt: "Check the board."
`

func TestScheduleSchema(t *testing.T) {
	runCases(t, "schedules", []schemaCase{
		{name: "minimal", spec: scheduleBase},
		{name: "everything set", spec: scheduleBase + "  timeZone: Europe/Warsaw\n  overlap: Queue\n  missed: Skip\n  suspend: true\n  policyRef: {name: nightly}\n"},
		{name: "four fields", spec: strings.Replace(scheduleBase, "0 9 * * 1-5", "9 * * 1-5", 1), want: "schedule"},
		{name: "six fields", spec: strings.Replace(scheduleBase, "0 9 * * 1-5", "0 0 9 * * 1-5", 1), want: "schedule"},
		{name: "a macro is not five fields", spec: strings.Replace(scheduleBase, "0 9 * * 1-5", "@daily", 1), want: "schedule"},
		{name: "schedule is required", spec: "  agent: reviewer\n  prompt: x\n", want: "schedule"},
		{name: "Local is refused", spec: scheduleBase + "  timeZone: Local\n", want: "Local"},
		{name: "a time zone has no spaces", spec: scheduleBase + "  timeZone: \"Europe/War saw\"\n", want: "timeZone"},
		{name: "overlap is an enum", spec: scheduleBase + "  overlap: Parallel\n", want: "overlap"},
		{name: "missed is an enum", spec: scheduleBase + "  missed: All\n", want: "missed"},
		{name: "agent is required", spec: "  schedule: \"* * * * *\"\n  prompt: x\n", want: "agent"},
		{name: "prompt is required", spec: "  schedule: \"* * * * *\"\n  agent: reviewer\n", want: "prompt"},
		{name: "prompt is not empty", spec: "  schedule: \"* * * * *\"\n  agent: reviewer\n  prompt: \"\"\n", want: "prompt"},
		{name: "suspend is a boolean", spec: scheduleBase + "  suspend: 3\n", want: "suspend"},
	})
	k := loadKind(t, "schedules")
	obj, errs := k.admit(t, k.header()+"spec:\n"+scheduleBase)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	spec := obj["spec"].(map[string]any)
	for field, want := range map[string]any{"timeZone": "UTC", "overlap": "Skip", "missed": "RunOnce", "suspend": false} {
		if spec[field] != want {
			t.Errorf("%s defaults to %v, want %v", field, spec[field], want)
		}
	}
}

func TestRunPolicySchema(t *testing.T) {
	runCases(t, "runpolicies", []schemaCase{
		{name: "empty policy is valid, all defaults", spec: "  {}\n"},
		{name: "everything set", spec: `  concurrency: {perAgent: 3, perGroup: 1}
  quotas:
  - {scope: Group, max: 8, per: 24h}
  - {scope: Agent, max: 100, per: 24h}
  - {scope: Global, max: 400, per: 24h}
  holdWindow: 60s
  holdMaxWait: 5m
  retry: {backoff: 30s, maxBackoff: 10m}
  silentAfter: 20m
  maxAttempts: 3
  priority: 10
`},
		{name: "a quota needs max", spec: "  quotas: [{scope: Group, per: 24h}]\n", want: "max"},
		{name: "a quota needs a scope", spec: "  quotas: [{max: 1, per: 24h}]\n", want: "scope"},
		{name: "a quota needs per", spec: "  quotas: [{scope: Group, max: 1}]\n", want: "per"},
		{name: "a quota max is positive", spec: "  quotas: [{scope: Group, max: 0, per: 24h}]\n", want: "max"},
		{name: "a quota scope is an enum", spec: "  quotas: [{scope: Repo, max: 1, per: 24h}]\n", want: "scope"},
		{name: "a quota period is a duration", spec: "  quotas: [{scope: Group, max: 1, per: day}]\n", want: "per"},
		{name: "a quota period is not negative", spec: "  quotas: [{scope: Group, max: 1, per: -1h}]\n", want: "per"},
		{name: "one quota per scope and period", spec: "  quotas: [{scope: Group, max: 1, per: 24h}, {scope: Group, max: 2, per: 24h}]\n", want: "Duplicate"},
		{name: "the same scope may have two periods", spec: "  quotas: [{scope: Group, max: 5, per: 1h}, {scope: Group, max: 8, per: 24h}]\n"},
		{name: "per-group concurrency is positive", spec: "  concurrency: {perGroup: 0}\n", want: "perGroup"},
		{name: "per-agent concurrency is positive", spec: "  concurrency: {perAgent: 0}\n", want: "perAgent"},
		{name: "max attempts is positive", spec: "  maxAttempts: 0\n", want: "maxAttempts"},
		{name: "max attempts has a ceiling", spec: "  maxAttempts: 21\n", want: "maxAttempts"},
		{name: "priority has a ceiling", spec: "  priority: 1000\n", want: "priority"},
		{name: "silentAfter is a duration", spec: "  silentAfter: later\n", want: "silentAfter"},
		{name: "backoff is a duration", spec: "  retry: {backoff: soon}\n", want: "backoff"},
		{name: "holdWindow is a duration", spec: "  holdWindow: 1\n", want: "holdWindow"},
	})
	k := loadKind(t, "runpolicies")
	obj, errs := k.admit(t, k.header()+"spec: {}\n")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	spec := obj["spec"].(map[string]any)
	want := map[string]any{"holdWindow": "60s", "holdMaxWait": "5m", "silentAfter": "20m", "maxAttempts": int64(3), "priority": int64(0)}
	for field, w := range want {
		if spec[field] != w {
			t.Errorf("%s defaults to %v, want %v", field, spec[field], w)
		}
	}
	if got := spec["concurrency"].(map[string]any)["perGroup"]; got != int64(1) {
		t.Errorf("perGroup defaults to %v, want 1", got)
	}
	if got := spec["retry"].(map[string]any); got["backoff"] != "30s" || got["maxBackoff"] != "10m" {
		t.Errorf("retry defaults to %v", got)
	}
}

const repositoryBase = `  forge: GitHub
  project: default
  url: https://github.com/example-owner/app-a
  readCredentialRef: {name: github-read, key: token}
`

func TestRepositorySchema(t *testing.T) {
	runCases(t, "repositories", []schemaCase{
		{name: "minimal", spec: repositoryBase},
		{name: "GitLab with write credentials and gate rules", spec: `  forge: GitLab
  project: default
  url: https://gitlab.com/example-owner/gl-app-a
  readCredentialRef: {name: gitlab-read, key: token}
  writeCredentialRef: {name: gitlab-write, key: token}
  gate:
  - {refs: ["refs/heads/main", "refs/tags/*"], action: Refuse}
  - {refs: ["refs/heads/kagent/*"], requesterAgents: [kagent/implementor], action: Allow}
  - {refs: ["refs/heads/*"]}
  agents: [kagent/implementor, other/implementor]
`},
		{name: "every agent", spec: repositoryBase + "  agents: [\"*\"]\n"},
		{name: "an agent has a namespace", spec: repositoryBase + "  agents: [implementor]\n", want: "agents"},
		{name: "an agent is no pattern", spec: repositoryBase + "  agents: [\"kagent/*\"]\n", want: "agents"},
		{name: "agents are a set", spec: repositoryBase + "  agents: [a/b, a/b]\n", want: "Duplicate"},
		{name: "a requester agent has a namespace", spec: repositoryBase + "  gate: [{refs: [\"refs/heads/*\"], requesterAgents: [implementor]}]\n", want: "requesterAgents"},
		{name: "forge is required", spec: strings.Replace(repositoryBase, "  forge: GitHub\n", "", 1), want: "forge"},
		{name: "project is required", spec: strings.Replace(repositoryBase, "  project: default\n", "", 1), want: "project"},
		{name: "forge is an enum", spec: strings.Replace(repositoryBase, "GitHub", "Bitbucket", 1), want: "forge"},
		{name: "the url is https", spec: strings.Replace(repositoryBase, "https://", "http://", 1), want: "url"},
		{name: "the url has no spaces", spec: strings.Replace(repositoryBase, "example-owner/app-a", "a b", 1), want: "url"},
		{name: "read credentials are optional", spec: strings.Replace(repositoryBase, "  readCredentialRef: {name: github-read, key: token}\n", "", 1)},
		{name: "a credential name is a DNS name", spec: strings.Replace(repositoryBase, "github-read", "GitHub_Read", 1), want: "name"},
		{name: "a credential needs a key", spec: strings.Replace(repositoryBase, "{name: github-read, key: token}", "{name: github-read}", 1), want: "key"},
		{name: "a gate action is an enum", spec: repositoryBase + "  gate: [{refs: [\"refs/heads/*\"], action: Maybe}]\n", want: "action"},
		{name: "a gate rule needs refs", spec: repositoryBase + "  gate: [{action: Allow}]\n", want: "refs"},
		{name: "a gate rule needs non-empty refs", spec: repositoryBase + "  gate: [{refs: [], action: Allow}]\n", want: "refs"},
		{name: "a requester agent is two DNS labels", spec: repositoryBase + "  gate: [{refs: [\"refs/heads/*\"], requesterAgents: [kagent/Bad_Agent]}]\n", want: "requesterAgents"},
	})
	k := loadKind(t, "repositories")
	obj, errs := k.admit(t, k.header()+"spec:\n"+repositoryBase+"  gate: [{refs: [\"refs/heads/*\"]}]\n")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	rule := obj["spec"].(map[string]any)["gate"].([]any)[0].(map[string]any)
	if rule["action"] != "Hold" {
		t.Errorf("a gate rule without action defaults to %v, want Hold", rule["action"])
	}
	gate := k.structural.Properties["spec"].Properties["gate"]
	if gate.XListType == nil || *gate.XListType != "atomic" {
		t.Errorf("gate must be an atomic list, the first match wins")
	}
}

func TestASecretReferenceCannotCarryAValue(t *testing.T) {
	k := loadKind(t, "webhooks")
	obj, errs := k.admit(t, k.header()+"spec:\n"+strings.Replace(webhookBase, "key: WEBHOOK_SECRET}", "key: WEBHOOK_SECRET, value: hunter2}", 1))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	ref := obj["spec"].(map[string]any)["signature"].(map[string]any)["secretRef"].(map[string]any)
	if _, kept := ref["value"]; kept {
		t.Fatalf("a value next to the reference survives pruning: %v", ref)
	}
}

func TestGroupMarkerEqualsTheBrandGroup(t *testing.T) {
	raw, err := os.ReadFile("groupversion_info.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "+groupName="+brand.APIGroup+"\n") {
		t.Fatalf("the +groupName marker of groupversion_info.go is not brand.APIGroup %q", brand.APIGroup)
	}
}

// Every example is a valid object of its kind, and decodes strictly into the Go types.
func TestExamplesAreValid(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("examples", "*.yaml"))
	if err != nil || len(files) < 6 {
		t.Fatalf("examples: %v %v", files, err)
	}
	plurals := map[string]string{"Webhook": "webhooks", "Schedule": "schedules", "RunPolicy": "runpolicies", "Repository": "repositories"}
	targets := map[string]func() any{
		"Webhook": func() any { return &v1alpha1.Webhook{} }, "Schedule": func() any { return &v1alpha1.Schedule{} },
		"RunPolicy": func() any { return &v1alpha1.RunPolicy{} }, "Repository": func() any { return &v1alpha1.Repository{} },
	}
	seen := map[string]int{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var head struct{ Kind string }
		if err := yaml.Unmarshal(raw, &head); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		plural, ok := plurals[head.Kind]
		if !ok {
			t.Fatalf("%s: kind %q", f, head.Kind)
		}
		seen[head.Kind]++
		k := loadKind(t, plural)
		if _, errs := k.admit(t, string(raw)); len(errs) > 0 {
			t.Errorf("%s: %v", f, errs)
		}
		if err := yaml.UnmarshalStrict(raw, targets[head.Kind]()); err != nil {
			t.Errorf("%s does not decode into the Go types: %v", f, err)
		}
	}
	if seen["Webhook"] < 2 || seen["Schedule"] < 1 || seen["RunPolicy"] < 1 || seen["Repository"] < 1 {
		t.Errorf("examples per kind: %v", seen)
	}
}
