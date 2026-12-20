package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// SignatureType is how a delivery proves it comes from the forge.
// +kubebuilder:validation:Enum=github-hmac-sha256;gitlab-token;hmac-sha256
type SignatureType string

const (
	// SignatureGitHubHMACSHA256 is the HMAC SHA-256 of the raw body in X-Hub-Signature-256.
	SignatureGitHubHMACSHA256 SignatureType = "github-hmac-sha256"
	// SignatureGitLabToken is the shared secret in X-Gitlab-Token.
	SignatureGitLabToken SignatureType = "gitlab-token"
	// SignatureHMACSHA256 is the HMAC SHA-256 of the raw body in a header the webhook names.
	SignatureHMACSHA256 SignatureType = "hmac-sha256"
)

// EventName is the kind of delivery a rule listens to. GitHub uses the
// X-GitHub-Event names; GitLab "Merge Request Hook" is merge_request and
// "Note Hook" is note. A Generic webhook takes any name of safe text.
// +kubebuilder:validation:MaxLength=64
// +kubebuilder:validation:Pattern=`^[A-Za-z0-9_.:-]+$`
type EventName string

const (
	EventPullRequest              EventName = "pull_request"
	EventPullRequestReviewComment EventName = "pull_request_review_comment"
	EventPullRequestReview        EventName = "pull_request_review"
	EventIssueComment             EventName = "issue_comment"
	EventMergeRequest             EventName = "merge_request"
	EventNote                     EventName = "note"
)

// EventState is the state of the pull request or merge request.
// +kubebuilder:validation:Enum=open;closed;merged;locked
type EventState string

// ReviewState is the state of a pull request review, in lower case.
// +kubebuilder:validation:Enum=approved;changes_requested;commented;dismissed;pending
type ReviewState string

// TextField is a field of the event that holds text written by someone else.
// +kubebuilder:validation:Enum=title;body;comment
type TextField string

const (
	TextTitle   TextField = "title"
	TextBody    TextField = "body"
	TextComment TextField = "comment"
)

// WebhookSpec describes the deliveries of one forge that start agent work. The
// delivery URL is /hooks/{metadata.name}.
//
// A delivery is checked in this order: signature over the raw body, the scope
// of this object (repositories or projects, senders, authors, commenters),
// then every rule. Each rule that matches makes one piece of work.
// +kubebuilder:validation:XValidation:rule="self.provider != 'GitHub' || (self.signature.type == 'github-hmac-sha256' && has(self.repositories) && !has(self.projects) && !has(self.generic) && has(self.senders) && has(self.authors) && self.rules.all(r, r.events.all(e, e.name in ['pull_request', 'pull_request_review_comment', 'pull_request_review', 'issue_comment'])))",message="a GitHub webhook has signature type github-hmac-sha256, repositories (no projects), senders and authors, no generic source, and only GitHub event names"
// +kubebuilder:validation:XValidation:rule="self.provider != 'GitLab' || (self.signature.type == 'gitlab-token' && has(self.projects) && !has(self.repositories) && !has(self.generic) && has(self.senders) && has(self.authors) && self.rules.all(r, r.events.all(e, e.name in ['merge_request', 'note'])))",message="a GitLab webhook has signature type gitlab-token, projects (no repositories), senders and authors, no generic source, and only GitLab event names"
// +kubebuilder:validation:XValidation:rule="self.provider != 'Generic' || (self.signature.type == 'hmac-sha256' && has(self.generic) && has(self.generic.eventHeader) != has(self.generic.eventName) && !has(self.repositories) && !has(self.projects) && !has(self.senders) && !has(self.authors) && !has(self.commenters))",message="a Generic webhook has signature type hmac-sha256 and a generic source that names the event by eventHeader or by eventName, and no repositories, projects, senders, authors or commenters"
type WebhookSpec struct {
	// Provider is the forge that sends the deliveries, or Generic.
	// +required
	// +kubebuilder:validation:Enum=GitHub;GitLab;Generic
	Provider Provider `json:"provider"`
	// Generic says how a Generic webhook reads its deliveries.
	// +optional
	Generic *GenericSource `json:"generic,omitempty"`
	// Signature says how a delivery is authenticated.
	// +required
	Signature WebhookSignature `json:"signature"`
	// Enabled switches the receiver for this object on or off. A disabled
	// webhook answers 404. Absent means true.
	// +optional
	// +kubebuilder:default=true
	Enabled *bool `json:"enabled,omitempty"`
	// Repositories lists the GitHub repositories as owner/name. A delivery
	// from any other repository is ignored.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=256
	// +kubebuilder:validation:items:Pattern=`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`
	// +kubebuilder:validation:items:MaxLength=200
	Repositories []string `json:"repositories,omitempty"`
	// Projects lists the GitLab projects by numeric id. Only the id is
	// trusted; the path is a label for prompts and is never compared.
	// +optional
	// +listType=map
	// +listMapKey=id
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=256
	Projects []GitLabProject `json:"projects,omitempty"`
	// Senders lists who may cause a delivery. Anyone else is ignored. A
	// GitHub or GitLab webhook needs it; a Generic one has none.
	// +optional
	Senders ActorList `json:"senders,omitzero"`
	// Authors lists who may have opened the pull request or merge request
	// that a delivery is about. Anyone else is ignored. A GitHub or GitLab
	// webhook needs it; a Generic one has none.
	// +optional
	Authors ActorList `json:"authors,omitzero"`
	// Commenters lists who may have written the comment, review or note of a
	// delivery that carries one. Absent means that only senders and authors
	// are checked.
	// +optional
	Commenters *ActorList `json:"commenters,omitempty"`
	// Rules say which deliveries start which agent and with what prompt.
	// +required
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	Rules []WebhookRule `json:"rules"`
}

// WebhookSignature names the check on the raw body and the Secret that holds
// the shared secret. The secret must be at least 32 characters long; the
// receiver refuses an empty or short one.
type WebhookSignature struct {
	// Type is github-hmac-sha256 or gitlab-token.
	// +required
	Type SignatureType `json:"type"`
	// SecretRef is the Secret key with the shared secret.
	// +required
	SecretRef SecretKeyReference `json:"secretRef"`
}

// GenericSource says how a Generic webhook reads a delivery. The signature is
// the hex HMAC SHA-256 of the raw body, with or without a "sha256=" prefix.
type GenericSource struct {
	// SignatureHeader carries the signature. Absent means X-Signature-256.
	// +optional
	// +kubebuilder:default=X-Signature-256
	// +kubebuilder:validation:MaxLength=100
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+$`
	SignatureHeader *string `json:"signatureHeader,omitempty"`
	// DeliveryIDHeader carries the id of a delivery. Absent means that the
	// digest of the body alone decides that a delivery counts once.
	// +optional
	// +kubebuilder:validation:MaxLength=100
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+$`
	DeliveryIDHeader *string `json:"deliveryIdHeader,omitempty"`
	// EventHeader carries the event name. Set this or EventName.
	// +optional
	// +kubebuilder:validation:MaxLength=100
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+$`
	EventHeader *string `json:"eventHeader,omitempty"`
	// EventName is the one event name every delivery has. Set this or EventHeader.
	// +optional
	EventName *EventName `json:"eventName,omitempty"`
	// GroupKeyPath is the path of the JSON field, as names joined by dots,
	// whose text or integer value joins deliveries into one piece of work.
	// Absent, or a value that is missing or not safe text, means no grouping.
	// +optional
	// +kubebuilder:validation:MaxLength=200
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`
	GroupKeyPath *string `json:"groupKeyPath,omitempty"`
	// StaleAfterPath is the path of the JSON field, as names joined by dots,
	// whose RFC 3339 time says when the delivery is no longer worth a run: a
	// run not started by then is cancelled. Absent, or a value that is
	// missing or not a time, means the run never goes stale.
	// +optional
	// +kubebuilder:validation:MaxLength=200
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`
	StaleAfterPath *string `json:"staleAfterPath,omitempty"`
}

// GitLabProject is one listed GitLab project.
type GitLabProject struct {
	// ID is the numeric project id.
	// +required
	// +kubebuilder:validation:Minimum=1
	ID int64 `json:"id"`
	// Path is the project path for prompts, for example example-owner/gl-app-a.
	// +optional
	// +kubebuilder:validation:MaxLength=255
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)+$`
	Path *string `json:"path,omitempty"`
}

// ActorList names people by login or by numeric id. An actor is in the list
// when its login is listed or its id is listed.
// +kubebuilder:validation:AtLeastOneOf=logins;ids
type ActorList struct {
	// Logins are user names, compared exactly.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:Pattern=`^[A-Za-z0-9_.-]{1,255}$`
	Logins []string `json:"logins,omitempty"`
	// IDs are numeric user ids. GitLab payloads carry them as numbers; text
	// that looks like a number is not an id.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:Minimum=1
	IDs []int64 `json:"ids,omitempty"`
}

// WebhookRule starts one agent for deliveries that pass all of its filters.
// A filter that is absent is not applied; a filter on a value the delivery
// does not carry does not match.
type WebhookRule struct {
	// Name identifies the rule inside the webhook.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Name string `json:"name"`
	// Events lists the deliveries the rule listens to.
	// +required
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=8
	Events []EventSelector `json:"events"`
	// BaseBranches are patterns for the branch the change targets.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:items:MaxLength=255
	// +kubebuilder:validation:items:Pattern=`^[A-Za-z0-9._/*-]+$`
	BaseBranches []string `json:"baseBranches,omitempty"`
	// HeadBranches are patterns for the branch the change comes from. A
	// delivery that does not carry the head branch (a GitHub issue_comment)
	// never matches a rule that lists them.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:items:MaxLength=255
	// +kubebuilder:validation:items:Pattern=`^[A-Za-z0-9._/*-]+$`
	HeadBranches []string `json:"headBranches,omitempty"`
	// Draft matches the draft flag exactly. A delivery without the flag does not match.
	// +optional
	Draft *bool `json:"draft,omitempty"`
	// Fork matches whether the head lives in another repository than the base.
	// A delivery that cannot tell does not match.
	// +optional
	Fork *bool `json:"fork,omitempty"`
	// States lists the allowed states of the pull request or merge request.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=4
	States []EventState `json:"states,omitempty"`
	// ReviewStates lists the allowed states of a review.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=5
	ReviewStates []ReviewState `json:"reviewStates,omitempty"`
	// ExcludeReviewStates lists review states that never match.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=5
	ExcludeReviewStates []ReviewState `json:"excludeReviewStates,omitempty"`
	// RequireBody refuses a comment, review or note whose text is blank.
	// +optional
	RequireBody *bool `json:"requireBody,omitempty"`
	// Markers refuses text that carries a marker.
	// +optional
	Markers *MarkerRules `json:"markers,omitempty"`
	// Agent is the name of the kagent agent that does the work.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Agent string `json:"agent"`
	// Project is the project the runs of the rule are bound to. Required for a
	// global agent; for any other agent it is absent or the project of the agent.
	// +optional
	// +kubebuilder:validation:MaxLength=40
	// +kubebuilder:validation:Pattern=`^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$`
	Project string `json:"project,omitempty"`
	// Prompt is a Go text/template for the first message to the agent. It
	// reads ids and links by default: .Provider .Event .Name .Action
	// .Repository .RepositoryID .ProjectID .Number .HeadSHA .CommentID .CommentURL. The
	// fields .Title .Body and .Comment exist only when listed in textFields.
	// A field outside this list is refused when the webhook is validated.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=8192
	Prompt string `json:"prompt"`
	// TextFields opts in to text written by someone else. Each listed field
	// reaches the prompt inside a block marked as data, with a random
	// boundary that does not occur in the text, cut to textLimit.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=3
	TextFields []TextField `json:"textFields,omitempty"`
	// TextLimit is the most characters of each text field. Absent means 2000.
	// +optional
	// +kubebuilder:default=2000
	// +kubebuilder:validation:Minimum=100
	// +kubebuilder:validation:Maximum=20000
	TextLimit *int32 `json:"textLimit,omitempty"`
	// Grouping decides which deliveries join one piece of work.
	// +optional
	Grouping *Grouping `json:"grouping,omitempty"`
	// PolicyRef is the RunPolicy for the work. Absent means the service defaults.
	// +optional
	PolicyRef *PolicyReference `json:"policyRef,omitempty"`
}

// EventSelector picks one kind of delivery and, optionally, its actions.
type EventSelector struct {
	// Name is the delivery kind.
	// +required
	Name EventName `json:"name"`
	// Actions lists the normalised actions: opened, reopened, synchronize,
	// ready_for_review, closed, merged, created, submitted, edited, and the
	// forge's own other action names in lower case. GitLab "open" is opened,
	// "reopen" is reopened, an "update" with a new commit is synchronize and
	// an "update" that takes the draft flag off is ready_for_review. Absent
	// means every action.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:items:Pattern=`^[a-z_]{1,40}$`
	Actions []string `json:"actions,omitempty"`
}

// MarkerRules keeps an agent from answering its own comments. Every string in
// except is removed from the text first; the delivery is refused when any
// string in deny is still in the text.
type MarkerRules struct {
	// Deny lists the strings that refuse a delivery, for example "<!-- kagent:".
	// +required
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=200
	Deny []string `json:"deny"`
	// Except lists the strings that do not count.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=200
	Except []string `json:"except,omitempty"`
}

// Grouping makes deliveries about the same thing one piece of work.
type Grouping struct {
	// Key is a template over the same fields as the prompt, without the text
	// fields. The agent name is always appended. Absent means
	// {{.Provider}}/{{.RepositoryID}}/{{.Number}}. A key that renders empty
	// means no grouping. RepositoryID is the GitHub repository as verified, or
	// the GitLab project id; a key that does not read it is refused unless
	// acrossRepositories is true, because deliveries of different repositories
	// would then share a group.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	Key *string `json:"key,omitempty"`
	// AcrossRepositories says that a key without RepositoryID is meant:
	// deliveries of different repositories may share a group. Absent means false.
	// +optional
	AcrossRepositories *bool `json:"acrossRepositories,omitempty"`
	// Window is how long the work is held after the last delivery of its
	// group. Absent means the holdWindow of the policy.
	// +optional
	Window *Duration `json:"window,omitempty"`
}

// WebhookStatus is what the controller observed.
type WebhookStatus struct {
	// ObservedGeneration is the generation of the spec that conditions describe.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Conditions report whether the webhook is usable: Ready.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=webhooks,singular=webhook,scope=Namespaced
// +kubebuilder:printcolumn:name="Provider",type=string,JSONPath=`.spec.provider`
// +kubebuilder:printcolumn:name="Enabled",type=boolean,JSONPath=`.spec.enabled`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// Webhook receives the deliveries of one forge at /hooks/{name}.
type Webhook struct {
	metav1.TypeMeta `json:",inline"`
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`
	// +required
	Spec WebhookSpec `json:"spec"`
	// +optional
	Status WebhookStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// WebhookList contains Webhook resources.
type WebhookList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Webhook `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(GroupVersion, &Webhook{}, &WebhookList{})
		return nil
	})
}
