package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// GateAction is what the push gate does with a push.
// +kubebuilder:validation:Enum=Hold;Allow;Refuse
type GateAction string

const (
	// GateHold stores the push as a change and waits for a person. This is the default.
	GateHold GateAction = "Hold"
	// GateAllow pushes at once.
	GateAllow GateAction = "Allow"
	// GateRefuse rejects the push.
	GateRefuse GateAction = "Refuse"
)

// ForcePushAction is what the push gate does with a force push.
// +kubebuilder:validation:Enum=Refuse;Ask
type ForcePushAction string

const (
	// ForcePushRefuse rejects a force push. This is the default.
	ForcePushRefuse ForcePushAction = "Refuse"
	// ForcePushAsk holds a force push for a person, whatever the action of the rule says.
	ForcePushAsk ForcePushAction = "Ask"
)

// RepositorySpec describes one repository that agents clone and push to.
type RepositorySpec struct {
	// Project is the project the repository belongs to. Its url must be one of the repositories
	// of that project, and only agents of that project may use it.
	// +required
	// +kubebuilder:validation:MaxLength=40
	// +kubebuilder:validation:Pattern=`^[a-z][a-z0-9-]{0,38}[a-z0-9]$`
	Project string `json:"project"`
	// Forge is GitHub or GitLab.
	// +required
	// +kubebuilder:validation:Enum=GitHub;GitLab
	Forge Provider `json:"forge"`
	// URL is the https address of the repository.
	// +required
	// +kubebuilder:validation:MaxLength=512
	// +kubebuilder:validation:Pattern=`^https://[^\s/]+(/[^\s/]+)+$`
	URL string `json:"url"`
	// ReadCredentialRef is the Secret key with a read-only token. Fetches and
	// clones through the gate use it. Absent means the gate reads the repository
	// without any credential, which is right for a public one; a named
	// credential that cannot be used never falls back to that.
	// +optional
	ReadCredentialRef *SecretKeyReference `json:"readCredentialRef,omitempty"`
	// WriteCredentialRef is the Secret key with the token that only the gate
	// holds. Absent means no push can ever leave through the gate.
	// +optional
	WriteCredentialRef *SecretKeyReference `json:"writeCredentialRef,omitempty"`
	// Agents lists the agents that may fetch and push, as namespace/name, or "*"
	// for every agent. Absent or empty means none: the repository then does not
	// exist for any agent, and the Ready condition says so.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MaxLength=127
	// +kubebuilder:validation:items:Pattern=`^(\*|[a-z0-9]([-a-z0-9]*[a-z0-9])?/[a-z0-9]([-a-z0-9]*[a-z0-9])?)$`
	Agents []string `json:"agents,omitempty"`
	// Gate says what happens to a push. Rules are read in order and the first
	// that matches decides; a push that matches none is held.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=64
	Gate []GateRule `json:"gate,omitempty"`
}

// GateRule decides pushes to some refs by some agents.
type GateRule struct {
	// Refs are patterns for the pushed ref, for example refs/heads/kagent/*.
	// A star matches any run of characters, including a slash.
	// +required
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	// +kubebuilder:validation:items:MaxLength=255
	// +kubebuilder:validation:items:Pattern=`^[A-Za-z0-9._/*-]+$`
	Refs []string `json:"refs"`
	// RequesterAgents lists the agents the rule applies to, as namespace/name.
	// Absent means every agent that may use the repository.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	// +kubebuilder:validation:items:MaxLength=127
	// +kubebuilder:validation:items:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?/[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	RequesterAgents []string `json:"requesterAgents,omitempty"`
	// Action is Hold, Allow or Refuse. Absent means Hold.
	// +optional
	// +kubebuilder:default=Hold
	Action *GateAction `json:"action,omitempty"`
	// ForcePush is Refuse or Ask. Absent means Refuse. Ask holds a push that does not
	// contain the branch of the forge for a person, also when Action is Allow; nothing
	// else lets such a push pass. The default branch and a branch that the forge reports
	// as protected are refused whatever this says.
	// +optional
	// +kubebuilder:default=Refuse
	ForcePush *ForcePushAction `json:"forcePush,omitempty"`
}

// RepositoryStatus is what the controller observed.
type RepositoryStatus struct {
	// ObservedGeneration is the generation of the spec that conditions describe.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions report whether the repository is usable: Ready.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=repositories,singular=repository,scope=Namespaced
// +kubebuilder:printcolumn:name="Forge",type=string,JSONPath=`.spec.forge`
// +kubebuilder:printcolumn:name="URL",type=string,JSONPath=`.spec.url`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`

// Repository names a repository and the rules of the push gate for it.
type Repository struct {
	metav1.TypeMeta `json:",inline"`
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`
	// +required
	Spec RepositorySpec `json:"spec"`
	// +optional
	Status RepositoryStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// RepositoryList contains Repository resources.
type RepositoryList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Repository `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(GroupVersion, &Repository{}, &RepositoryList{})
		return nil
	})
}
