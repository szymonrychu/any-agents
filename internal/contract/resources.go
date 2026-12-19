package contract

import "github.com/szymonrychu/any-agents/internal/ops"

// ResourceKind describes a Kubernetes kind the console can read and maybe write.
type ResourceKind struct {
	ID         string `json:"id" jsonschema:"the id used in paths, e.g. agents"`
	Group      string `json:"group" jsonschema:"API group"`
	Version    string `json:"version" jsonschema:"API version served"`
	Kind       string `json:"kind" jsonschema:"Kubernetes kind"`
	Title      string `json:"title" jsonschema:"name shown to a person"`
	Section    string `json:"section" jsonschema:"the settings section it appears in"`
	Writable   bool   `json:"writable" jsonschema:"the console may write it (false for read-only kinds)"`
	Namespaced bool   `json:"namespaced" jsonschema:"objects live in a namespace"`
}

// Resource is one Kubernetes object, faithful to its CRD.
type Resource struct {
	Kind       string         `json:"kind" jsonschema:"resource kind id"`
	Namespace  string         `json:"namespace,omitempty" jsonschema:"namespace; empty for a cluster-scoped object"`
	Name       string         `json:"name" jsonschema:"object name"`
	Object     map[string]any `json:"object" jsonschema:"the complete object as the cluster has it, never holding secret values"`
	YAML       string         `json:"yaml" jsonschema:"the same object as YAML"`
	Version    string         `json:"version" jsonschema:"the resourceVersion; send it back as resource_version with a write"`
	Conditions []Condition    `json:"conditions" jsonschema:"status conditions"`
	UsedBy     []ObjectRef    `json:"used_by" jsonschema:"objects that refer to this one"`
	ManagedBy  ManagedBy      `json:"managed_by" jsonschema:"where the object comes from and whether it can be written"`
}

// ResourceKindListIn lists the kinds.
type ResourceKindListIn struct {
	ops.Page
}

// ResourceKindIn addresses a kind.
type ResourceKindIn struct {
	Kind string `json:"kind" jsonschema:"resource kind id, e.g. agents"`
}

// ResourceSchema is the schema the cluster serves for a kind.
type ResourceSchema struct {
	Kind   string         `json:"kind" jsonschema:"resource kind id"`
	Schema map[string]any `json:"schema" jsonschema:"the OpenAPI v3 schema of the served CRD"`
}

// ResourceListIn lists the objects of a kind.
type ResourceListIn struct {
	ops.Page
	Kind      string `json:"kind" jsonschema:"resource kind id, e.g. agents"`
	Namespace string `json:"namespace,omitempty" jsonschema:"only objects of this namespace"`
}

// ResourceIn addresses one object.
type ResourceIn struct {
	Kind      string `json:"kind" jsonschema:"resource kind id"`
	Namespace string `json:"namespace" jsonschema:"namespace; _ for a cluster-scoped object"`
	Name      string `json:"name" jsonschema:"object name"`
}

// ResourceApplyIn creates or replaces an object.
type ResourceApplyIn struct {
	Kind            string         `json:"kind" jsonschema:"resource kind id"`
	Namespace       string         `json:"namespace" jsonschema:"namespace; _ for a cluster-scoped object"`
	Name            string         `json:"name" jsonschema:"object name"`
	Object          map[string]any `json:"object,omitempty" jsonschema:"the object; give this or yaml"`
	YAML            string         `json:"yaml,omitempty" jsonschema:"the object as YAML; give this or object"`
	ResourceVersion string         `json:"resource_version,omitempty" jsonschema:"the version being replaced; absent creates, a stale one is a conflict"`
	DryRun          bool           `json:"dry_run,omitempty" jsonschema:"validate with the cluster and return the result without storing it"`
	Why
}

// ResourceDeleteIn deletes an object.
type ResourceDeleteIn struct {
	Kind            string `json:"kind" jsonschema:"resource kind id"`
	Namespace       string `json:"namespace" jsonschema:"namespace; _ for a cluster-scoped object"`
	Name            string `json:"name" jsonschema:"object name"`
	ResourceVersion string `json:"resource_version,omitempty" jsonschema:"the version being deleted; a stale one is a conflict"`
	Why
}

// ExposedSecretListIn lists the Secrets labelled for discovery.
type ExposedSecretListIn struct {
	ops.Page
	Namespace string `json:"namespace,omitempty" jsonschema:"only Secrets of this namespace; empty walks every namespace where discovery is on"`
}

// ExposedSecret is a Secret labelled for discovery: its name and the names of its keys.
type ExposedSecret struct {
	Name      string   `json:"name" jsonschema:"Secret name"`
	Namespace string   `json:"namespace" jsonschema:"Secret namespace"`
	Keys      []string `json:"keys" jsonschema:"names of the keys, sorted; never the values"`
}
