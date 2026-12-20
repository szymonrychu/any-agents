package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// OverlapPolicy says what happens when a fire time comes while the previous run of the schedule is still going.
// +kubebuilder:validation:Enum=Skip;Queue
type OverlapPolicy string

const (
	// OverlapSkip drops the new run.
	OverlapSkip OverlapPolicy = "Skip"
	// OverlapQueue queues the new run behind the running one.
	OverlapQueue OverlapPolicy = "Queue"
)

// MissedPolicy says what happens to fire times that passed while the service was down.
// +kubebuilder:validation:Enum=RunOnce;Skip
type MissedPolicy string

const (
	// MissedRunOnce makes one catch-up run, however many fire times were missed.
	MissedRunOnce MissedPolicy = "RunOnce"
	// MissedSkip drops every missed fire time.
	MissedSkip MissedPolicy = "Skip"
)

// ScheduleSpec starts one agent on a clock.
// +kubebuilder:validation:XValidation:rule="!has(self.timeZone) || self.timeZone != 'Local'",message="timeZone must not be Local: it would depend on the host"
type ScheduleSpec struct {
	// Schedule is a five-field cron expression: minute hour day-of-month
	// month day-of-week. Macros such as @daily are not accepted.
	// +required
	// +kubebuilder:validation:MaxLength=256
	// +kubebuilder:validation:Pattern=`^\s*\S+(\s+\S+){4}\s*$`
	Schedule string `json:"schedule"`
	// TimeZone is an IANA time zone name. Absent means UTC.
	// +optional
	// +kubebuilder:default="UTC"
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9_+/-]+$`
	TimeZone *string `json:"timeZone,omitempty"`
	// Agent is the name of the kagent agent that does the work.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Agent string `json:"agent"`
	// Prompt is the first message of every run.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=20000
	Prompt string `json:"prompt"`
	// Overlap is Skip or Queue. Absent means Skip.
	// +optional
	// +kubebuilder:default=Skip
	Overlap *OverlapPolicy `json:"overlap,omitempty"`
	// Missed is RunOnce or Skip. Absent means RunOnce.
	// +optional
	// +kubebuilder:default=RunOnce
	Missed *MissedPolicy `json:"missed,omitempty"`
	// Suspend stops new runs. Fire times that pass while suspended are dropped.
	// +optional
	// +kubebuilder:default=false
	Suspend *bool `json:"suspend,omitempty"`
	// PolicyRef is the RunPolicy for the runs. Absent means the service defaults.
	// +optional
	PolicyRef *PolicyReference `json:"policyRef,omitempty"`
	// Project is the project the runs are bound to. Required for a global agent;
	// for any other agent it is absent or the project of the agent.
	// +optional
	// +kubebuilder:validation:MaxLength=40
	// +kubebuilder:validation:Pattern=`^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$`
	Project string `json:"project,omitempty"`
}

// ScheduleStatus is what the controller observed.
type ScheduleStatus struct {
	// ObservedGeneration is the generation of the spec that conditions describe.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions report whether the schedule is usable: Ready.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=schedules,singular=schedule,scope=Namespaced
// +kubebuilder:printcolumn:name="Schedule",type=string,JSONPath=`.spec.schedule`
// +kubebuilder:printcolumn:name="Time zone",type=string,JSONPath=`.spec.timeZone`
// +kubebuilder:printcolumn:name="Agent",type=string,JSONPath=`.spec.agent`
// +kubebuilder:printcolumn:name="Suspended",type=boolean,JSONPath=`.spec.suspend`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`

// Schedule starts an agent on a cron clock owned by the service.
type Schedule struct {
	metav1.TypeMeta `json:",inline"`
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`
	// +required
	Spec ScheduleSpec `json:"spec"`
	// +optional
	Status ScheduleStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ScheduleList contains Schedule resources.
type ScheduleList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Schedule `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(GroupVersion, &Schedule{}, &ScheduleList{})
		return nil
	})
}
