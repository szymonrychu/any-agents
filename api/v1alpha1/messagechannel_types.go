package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// MemberTrigger says which messages of the channel wake a member session.
// +kubebuilder:validation:Enum=all;mention
type MemberTrigger string

// MemberSessions says which alive sessions of the member agent sit in the channel.
// +kubebuilder:validation:Enum=latest;all
type MemberSessions string

const (
	// SessionsLatest invites the alive session of the agent that was active last.
	SessionsLatest MemberSessions = "latest"
	// SessionsAll invites every alive session of the agent.
	SessionsAll MemberSessions = "all"
)

// ChannelMember is an agent whose sessions the channel keeps invited.
type ChannelMember struct {
	// Agent is the name of the kagent agent, as in Schedule.spec.agent.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Agent string `json:"agent"`
	// Trigger is all or mention. Absent means all.
	// +optional
	// +kubebuilder:default=all
	Trigger MemberTrigger `json:"trigger,omitempty"`
	// Sessions is latest or all. Absent means latest.
	// +optional
	// +kubebuilder:default=latest
	Sessions MemberSessions `json:"sessions,omitempty"`
}

// RunReports marks the channel as the place where the reports of ended runs go when no session can take them.
type RunReports struct {
	// Projects are the projects whose run reports the channel takes.
	// +required
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=20
	// +listType=set
	Projects []ProjectName `json:"projects"`
}

// ProjectName is the id of a project.
// +kubebuilder:validation:MaxLength=40
// +kubebuilder:validation:Pattern=`^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$`
type ProjectName string

// MessageChannelSpec declares one any-messages channel.
type MessageChannelSpec struct {
	// Project is the project whose tenant holds the channel and whose sessions the members are.
	// +required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="project is immutable"
	Project ProjectName `json:"project"`
	// MembersOnly makes the channel closed to sessions that are not members. Absent means open.
	// +optional
	// +kubebuilder:default=false
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="membersOnly is immutable"
	MembersOnly bool `json:"membersOnly,omitempty"`
	// Topic is the topic of the channel.
	// +optional
	Topic string `json:"topic,omitempty"`
	// Members are the agents whose sessions are invited.
	// +optional
	// +kubebuilder:validation:MaxItems=20
	// +listType=map
	// +listMapKey=agent
	Members []ChannelMember `json:"members,omitempty"`
	// RunReports makes the channel the sink of the run reports of the listed projects.
	// +optional
	RunReports *RunReports `json:"runReports,omitempty"`
}

// MemberStatus is a session the controller invited.
type MemberStatus struct {
	Agent   string        `json:"agent"`
	Session string        `json:"session"`
	Trigger MemberTrigger `json:"trigger"`
}

// MessageChannelStatus is what the controller observed.
type MessageChannelStatus struct {
	// ObservedGeneration is the generation of the spec that conditions describe.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions report whether the channel is usable: Ready and MembersResolved.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
	// Created says that the controller created the channel, so it archives it when the object is deleted.
	// +optional
	Created bool `json:"created,omitempty"`
	// Members are the sessions the controller invited.
	// +optional
	// +listType=atomic
	Members []MemberStatus `json:"members,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=messagechannels,singular=messagechannel,scope=Namespaced
// +kubebuilder:printcolumn:name="Project",type=string,JSONPath=`.spec.project`
// +kubebuilder:printcolumn:name="Members only",type=boolean,JSONPath=`.spec.membersOnly`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:validation:XValidation:rule="!self.metadata.name.startsWith('dm-') && !self.metadata.name.startsWith('spawn-')",message="the name must not start with dm- or spawn-: those channels belong to people and spawn rooms"

// MessageChannel declares an any-messages channel whose members are agents.
type MessageChannel struct {
	metav1.TypeMeta `json:",inline"`
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`
	// +required
	Spec MessageChannelSpec `json:"spec"`
	// +optional
	Status MessageChannelStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MessageChannelList contains MessageChannel resources.
type MessageChannelList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MessageChannel `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(GroupVersion, &MessageChannel{}, &MessageChannelList{})
		return nil
	})
}
