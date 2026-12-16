package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// QuotaScope is what a quota counts runs of.
// +kubebuilder:validation:Enum=Global;Agent;Group
type QuotaScope string

const (
	// QuotaGlobal counts every run that uses the policy.
	QuotaGlobal QuotaScope = "Global"
	// QuotaAgent counts the runs of each agent separately.
	QuotaAgent QuotaScope = "Agent"
	// QuotaGroup counts the runs of each group key separately. The group key
	// includes the agent, so one pull request has one count per agent.
	QuotaGroup QuotaScope = "Group"
)

// RunPolicySpec limits and recovers the runs that refer to it. Every field
// has a default, so an empty spec is a valid policy.
type RunPolicySpec struct {
	// Concurrency limits runs that go on at the same time.
	// +optional
	// +kubebuilder:default={}
	Concurrency *ConcurrencyLimits `json:"concurrency,omitempty"`
	// Quotas limit how many runs may start in a period. A run over a quota
	// waits with the reason "quota"; it is never dropped.
	// +optional
	// +listType=map
	// +listMapKey=scope
	// +listMapKey=per
	// +kubebuilder:validation:MaxItems=16
	Quotas []Quota `json:"quotas,omitempty"`
	// HoldWindow is how long a new run is held without a new event for its
	// group, so that one burst makes one run. Absent means 60s.
	// +optional
	// +kubebuilder:default="60s"
	HoldWindow *Duration `json:"holdWindow,omitempty"`
	// HoldMaxWait is the longest a run is held, however many events arrive. Absent means 5m.
	// +optional
	// +kubebuilder:default="5m"
	HoldMaxWait *Duration `json:"holdMaxWait,omitempty"`
	// Retry sets the pause before a run is tried again.
	// +optional
	// +kubebuilder:default={}
	Retry *RetryPolicy `json:"retry,omitempty"`
	// SilentAfter is how long a running turn may stay without an event before
	// the service looks at it and recovers it. Absent means 20m.
	// +optional
	// +kubebuilder:default="20m"
	SilentAfter *Duration `json:"silentAfter,omitempty"`
	// MaxAttempts is how many tries a run gets before it fails and needs a
	// person. Absent means 3.
	// +optional
	// +kubebuilder:default=3
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=20
	MaxAttempts *int32 `json:"maxAttempts,omitempty"`
	// Priority orders queued runs; a higher number goes first, then the older run. Absent means 0.
	// +optional
	// +kubebuilder:default=0
	// +kubebuilder:validation:Minimum=-100
	// +kubebuilder:validation:Maximum=100
	Priority *int32 `json:"priority,omitempty"`
}

// ConcurrencyLimits caps runs that go on at the same time.
type ConcurrencyLimits struct {
	// PerAgent is the most runs of one agent at once. Absent means no cap.
	// +optional
	// +kubebuilder:validation:Minimum=1
	PerAgent *int32 `json:"perAgent,omitempty"`
	// PerGroup is the most runs of one group at once. Absent means 1: events
	// for a group that is running wait for a follow-up run.
	// +optional
	// +kubebuilder:default=1
	// +kubebuilder:validation:Minimum=1
	PerGroup *int32 `json:"perGroup,omitempty"`
}

// Quota allows Max runs per period for each value of Scope.
type Quota struct {
	// Scope is what the quota counts: Global, Agent or Group.
	// +required
	Scope QuotaScope `json:"scope"`
	// Max is the most runs that may start in the period.
	// +required
	// +kubebuilder:validation:Minimum=1
	Max int32 `json:"max"`
	// Per is the length of the rolling period, for example 24h.
	// +required
	Per Duration `json:"per"`
}

// RetryPolicy sets the pause before a try; it doubles after each try up to MaxBackoff.
type RetryPolicy struct {
	// Backoff is the pause before the first retry. Absent means 30s.
	// +optional
	// +kubebuilder:default="30s"
	Backoff *Duration `json:"backoff,omitempty"`
	// MaxBackoff is the longest pause. Absent means 10m.
	// +optional
	// +kubebuilder:default="10m"
	MaxBackoff *Duration `json:"maxBackoff,omitempty"`
}

// RunPolicyStatus is what the controller observed.
type RunPolicyStatus struct {
	// ObservedGeneration is the generation of the spec that conditions describe.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions report whether the policy is usable: Ready.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=runpolicies,singular=runpolicy,scope=Namespaced
// +kubebuilder:printcolumn:name="Priority",type=integer,JSONPath=`.spec.priority`
// +kubebuilder:printcolumn:name="Attempts",type=integer,JSONPath=`.spec.maxAttempts`
// +kubebuilder:printcolumn:name="Silent after",type=string,JSONPath=`.spec.silentAfter`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`

// RunPolicy holds the limits, quotas and recovery settings that webhooks,
// schedules and manual runs refer to.
type RunPolicy struct {
	metav1.TypeMeta `json:",inline"`
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`
	// +required
	Spec RunPolicySpec `json:"spec"`
	// +optional
	Status RunPolicyStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// RunPolicyList contains RunPolicy resources.
type RunPolicyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []RunPolicy `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(GroupVersion, &RunPolicy{}, &RunPolicyList{})
		return nil
	})
}
