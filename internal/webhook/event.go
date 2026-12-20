// Package webhook receives deliveries from GitHub and GitLab and decides which
// agents they start. The decisions are pure functions over typed values:
// Normalise turns headers and a body into an Event, Match tests an Event
// against Webhook objects and says why not for every refusal, GroupKey names
// the group of a match and Render builds its prompt. Handler wraps them in the
// transport and authentication rules and hands accepted deliveries to a Sink.
package webhook

import (
	"fmt"
	"time"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
)

// Actor is a person as the forge names them: by login, by numeric id, or both.
// A value the delivery did not carry is the zero value.
type Actor struct {
	Login string
	ID    int64
}

// Event is one delivery in the same shape for both forges. Fields a delivery
// does not carry hold their zero value; Draft and Fork are pointers because
// "false" and "not known" differ. Text written by people (Title, Body,
// Comment) is kept raw here and reaches a prompt only through Render.
type Event struct {
	Provider v1alpha1.Provider
	Name     v1alpha1.EventName
	// Action is normalised: GitLab "open" is "opened", an "update" with a new
	// commit is "synchronize", and so on (see v1alpha1.EventSelector).
	Action string

	// Repository is the GitHub full name. For GitLab it is empty after
	// Normalise and holds the configured project path after Match, because a
	// GitLab project is trusted by id only.
	Repository string
	// RepositoryID identifies the repository and is never empty after Match:
	// the GitHub full name as verified against the list, or the GitLab project
	// id as a decimal. Unlike Repository it needs no configured label, so two
	// repositories never share it.
	RepositoryID string
	// ProjectID is the GitLab project id.
	ProjectID int64
	// Number is the pull request number or the merge request iid.
	Number int64

	Sender    Actor
	Author    Actor // of the pull request or merge request
	Commenter Actor // of the comment, review or note

	Draft       *bool
	Fork        *bool // the head lives in another repository than the base
	State       v1alpha1.EventState
	ReviewState v1alpha1.ReviewState
	BaseBranch  string
	HeadBranch  string
	HeadSHA     string // only a 40-digit lower-case hex string

	CommentID  int64
	CommentURL string // only an anchor in this repository

	Title   string
	Body    string
	Comment string

	// Group is the finished group key of a Generic delivery, without the
	// agent; empty means no grouping.
	Group string

	// StaleAfter is the time a Generic delivery names as its last useful
	// moment; nil means none.
	StaleAfter *time.Time
}

// Label is the event and action in one word, for example pull_request.opened; the event alone when there is no action.
func (e Event) Label() string {
	if e.Action == "" {
		return string(e.Name)
	}
	return fmt.Sprintf("%s.%s", e.Name, e.Action)
}

// carriesCommenter tells whether this kind of delivery has a comment, review
// or note, and so a commenter to check.
func (e Event) carriesCommenter() bool {
	switch e.Name {
	case v1alpha1.EventPullRequestReviewComment, v1alpha1.EventPullRequestReview, v1alpha1.EventIssueComment, v1alpha1.EventNote:
		return true
	}
	return false
}

// IgnoredError says that a delivery is well formed but of no interest: another
// event, another shape, a pull request that does not exist. The handler
// answers 204 and logs the reason, so a reason holds no text of the payload.
type IgnoredError struct{ Reason string }

func (e *IgnoredError) Error() string { return "ignored: " + e.Reason }

func ignored(reason string) error { return &IgnoredError{Reason: reason} }
