// Package kube is how the console reaches Kubernetes: the list of kinds it may touch, the dynamic
// access to them, where an object comes from (managed_by) and who refers to it (used_by). A kind
// that is not in Kinds is never read or written, and Secrets are only listed when labelled for
// discovery, by name and key names, with no watch.
package kube

import (
	"github.com/szymonrychu/any-agents/internal/brand"
)

// Groups the console knows.
const (
	GroupKagent = "api.kagent.dev"
	GroupATE    = "ate.dev"
	GroupMatrix = "matrix.szymonrychu.github.io"
)

// SecretsID is the id of the pseudo kind that shows a Secret by name and key names only.
const SecretsID = "secrets"

// LabelExposed marks a Secret that secret discovery may list, and LabelExposedValue is its value.
const (
	LabelExposed      = brand.Name + "/exposed"
	LabelExposedValue = "true"
)

// Section names the settings section a kind appears in.
type Section string

// The sections.
const (
	SectionAgents  Section = "agents"
	SectionModels  Section = "models"
	SectionTools   Section = "tools"
	SectionNetwork Section = "network"
	SectionRuntime Section = "runtime"
	SectionConsole Section = "console"
	SectionMatrix  Section = "matrix"
)

// Kind is one Kubernetes kind on the allow list. The served version and whether the kind is
// namespaced come from the CRD at run time; Namespaced here is what the RBAC manifests and their
// test rely on.
type Kind struct {
	ID         string // plural in lower case, used in paths
	Group      string
	Kind       string
	Title      string
	Section    Section
	Namespaced bool
	// Ours is one of the kinds the console owns; the controllers keep their status.
	Ours bool
}

// Plural is the resource name, which is the id.
func (k Kind) Plural() string { return k.ID }

// CRDName is the name of the CustomResourceDefinition that serves the kind.
func (k Kind) CRDName() string { return k.ID + "." + k.Group }

// Kinds is the allow list, in the order the UI shows it. Every kind is writable; the console
// refuses a write only to an object that git or helm manages. Anything else is not here, and
// RBAC (charts/any-agents/templates/rbac.yaml) is held to this list by a test.
var Kinds = []Kind{
	{ID: "agents", Group: GroupKagent, Kind: "Agent", Title: "Agents", Section: SectionAgents, Namespaced: true},
	{ID: "agenttemplates", Group: GroupKagent, Kind: "AgentTemplate", Title: "Agent templates", Section: SectionAgents, Namespaced: true},
	{ID: "harnesses", Group: GroupKagent, Kind: "Harness", Title: "Harnesses", Section: SectionRuntime, Namespaced: true},
	{ID: "modelconfigs", Group: GroupKagent, Kind: "ModelConfig", Title: "Model configs", Section: SectionModels, Namespaced: true},
	{ID: "modelproviderconfigs", Group: GroupKagent, Kind: "ModelProviderConfig", Title: "Model providers", Section: SectionModels, Namespaced: true},
	{ID: "remotemcpservers", Group: GroupKagent, Kind: "RemoteMCPServer", Title: "MCP servers", Section: SectionTools, Namespaced: true},
	{ID: "egresspolicies", Group: GroupKagent, Kind: "EgressPolicy", Title: "Egress policies", Section: SectionNetwork, Namespaced: true},
	{ID: "sandboxtemplates", Group: GroupKagent, Kind: "SandboxTemplate", Title: "Sandbox templates", Section: SectionRuntime, Namespaced: true},
	{ID: "workerpools", Group: GroupATE, Kind: "WorkerPool", Title: "Worker pools", Section: SectionRuntime, Namespaced: true},
	{ID: "sandboxconfigs", Group: GroupATE, Kind: "SandboxConfig", Title: "Sandbox configs", Section: SectionRuntime, Namespaced: false},
	{ID: "csidriverconfigs", Group: GroupATE, Kind: "CSIDriverConfig", Title: "CSI driver configs", Section: SectionRuntime, Namespaced: false},
	{ID: "webhooks", Group: brand.APIGroup, Kind: "Webhook", Title: "Webhooks", Section: SectionConsole, Namespaced: true, Ours: true},
	{ID: "schedules", Group: brand.APIGroup, Kind: "Schedule", Title: "Schedules", Section: SectionConsole, Namespaced: true, Ours: true},
	{ID: "runpolicies", Group: brand.APIGroup, Kind: "RunPolicy", Title: "Run policies", Section: SectionConsole, Namespaced: true, Ours: true},
	{ID: "repositories", Group: brand.APIGroup, Kind: "Repository", Title: "Repositories", Section: SectionConsole, Namespaced: true, Ours: true},
	{ID: "messagechannels", Group: brand.APIGroup, Kind: "MessageChannel", Title: "Message channels", Section: SectionConsole, Namespaced: true, Ours: true},
	{ID: "matrixconnectors", Group: GroupMatrix, Kind: "MatrixConnector", Title: "Matrix connector", Section: SectionMatrix, Namespaced: true},
	{ID: "matrixrooms", Group: GroupMatrix, Kind: "MatrixRoom", Title: "Matrix rooms", Section: SectionMatrix, Namespaced: true},
	{ID: "matrixaccessrules", Group: GroupMatrix, Kind: "MatrixAccessRule", Title: "Matrix access rules", Section: SectionMatrix, Namespaced: true},
}

// KindByID finds a kind of the allow list. Secrets are not one of them: see SecretsID.
func KindByID(id string) (Kind, bool) {
	for _, k := range Kinds {
		if k.ID == id {
			return k, true
		}
	}
	return Kind{}, false
}

// Annotations and labels that say where an object comes from.
const (
	AnnotationSourceRepository = brand.APIGroup + "/source-repository"
	AnnotationSourcePath       = brand.APIGroup + "/source-path"
	LabelManagedBy             = "app.kubernetes.io/managed-by"
	AnnotationHelmRelease      = "meta.helm.sh/release-name"
)
