package kagent

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
)

// AgentRef names a kagent Agent.
type AgentRef struct {
	Namespace string
	Name      string
}

// String returns "namespace/name".
func (a AgentRef) String() string { return a.Namespace + "/" + a.Name }

// ParseAgentRef reads "namespace/name".
func ParseAgentRef(s string) (AgentRef, error) {
	ns, name, ok := strings.Cut(s, "/")
	a := AgentRef{Namespace: ns, Name: name}
	if !ok || a.validate() != nil {
		return AgentRef{}, fmt.Errorf("%w: agent %q is not namespace/name", ErrInvalid, s)
	}
	return a, nil
}

var (
	dnsLabel     = regexp.MustCompile(`\A[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?\z`)
	dnsSubdomain = regexp.MustCompile(`\A[a-z0-9]([-a-z0-9]*[a-z0-9])?([.][a-z0-9]([-a-z0-9]*[a-z0-9])?)*\z`)
)

// validate checks that the agent is a DNS label and a DNS subdomain, as kagent requires; both
// become part of a URL path, so nothing else gets through.
func (a AgentRef) validate() error {
	if !dnsLabel.MatchString(a.Namespace) || len(a.Name) > 253 || !dnsSubdomain.MatchString(a.Name) {
		return fmt.Errorf("%w: invalid agent namespace or name", ErrInvalid)
	}
	return nil
}

// State is the state of a turn (an A2A task).
type State string

// The states of a turn.
const (
	StateSubmitted     State = "submitted"
	StateWorking       State = "working"
	StateInputRequired State = "input_required"
	StateCompleted     State = "completed"
	StateFailed        State = "failed"
	StateCanceled      State = "canceled"
	StateRejected      State = "rejected"
	StateAuthRequired  State = "auth_required"
	// StateUnknown is a state this client does not know; the raw task says which.
	StateUnknown State = "unknown"
)

var states = map[a2a.TaskState]State{
	a2a.TaskStateSubmitted:     StateSubmitted,
	a2a.TaskStateWorking:       StateWorking,
	a2a.TaskStateInputRequired: StateInputRequired,
	a2a.TaskStateCompleted:     StateCompleted,
	a2a.TaskStateFailed:        StateFailed,
	a2a.TaskStateCanceled:      StateCanceled,
	a2a.TaskStateRejected:      StateRejected,
	a2a.TaskStateAuthRequired:  StateAuthRequired,
}

// Ended says that the turn is over.
func (s State) Ended() bool {
	return s == StateCompleted || s == StateFailed || s == StateCanceled || s == StateRejected
}

// Turn is one turn of a session: an A2A task.
type Turn struct {
	// ID is the A2A task id.
	ID        string
	SessionID string
	State     State
	// Message is the text of the status message: the failure, or the sentence that comes with a
	// question. It is as kagent sent it and can hold a secret: it is not masked. Pass it through
	// transcript.Mask before it is stored, logged or shown.
	Message string
	// At is the time of the status.
	At time.Time
	// Ask is set while the turn waits for an answer.
	Ask *Ask
	// Task is the task as kagent returned it: history and artifacts, for the transcript package.
	Task *a2a.Task
}

// AskKind says what a waiting turn asks for.
type AskKind string

// The kinds of ask.
const (
	AskQuestion AskKind = "question"
	AskApproval AskKind = "approval"
)

// Ask is what a turn in input_required waits for. Its texts, the questions and the tool arguments,
// are as kagent sent them and can hold a secret: they are not masked. Pass them through
// transcript.Mask before they are stored, logged or shown.
type Ask struct {
	// ID correlates the answer. An approval request has no id of its own, so it is
	// "approval:" and the ids of its tools.
	ID        string
	Kind      AskKind
	Questions []Question
	Approvals []Approval
}

// Question is one question of an ask.
type Question struct {
	Text     string
	Choices  []string
	Multiple bool
}

// Approval is one tool call that waits for a decision.
type Approval struct {
	ID     string
	CallID string
	Name   string
	Args   map[string]any
}

// Started is the result of StartTurn.
type Started struct {
	SessionID string
	TaskID    string
	Turn      Turn
	// RenameErr is why the session did not get the name StartTurn was given; the turn was started
	// all the same. Rename the session again.
	RenameErr error
}

// Outcome says what became of a ContinueTurn.
type Outcome string

// The outcomes of ContinueTurn.
const (
	// OutcomeAccepted: kagent took the message; Turn is its task.
	OutcomeAccepted Outcome = "accepted"
	// OutcomeNotAccepted: kagent did not take it and nothing started; the same message id can be
	// sent again.
	OutcomeNotAccepted Outcome = "not_accepted"
	// OutcomeBusy: the session runs a turn; the message was not taken.
	OutcomeBusy Outcome = "busy"
	// OutcomeUnknown: the answer was lost, or the caller's context ended. A message that opens a
	// task can be sent again with the same id, kagent dedupes it. An answer to a waiting task is
	// not deduped: read the task first.
	OutcomeUnknown Outcome = "unknown"
)

// ContinueResult is the result of ContinueTurn and of the answers to a waiting turn. Outcome is
// empty when nothing was sent (the error says why).
type ContinueResult struct {
	Outcome Outcome
	Turn    Turn
}

// ListTurnsOptions selects a page of ListTurns.
type ListTurnsOptions struct {
	PageToken string
	// Limit is the page size, 1 to 100; 0 means 50.
	Limit int
	// NoHistory leaves the history out of the tasks.
	NoHistory bool
}

// TurnPage is a page of ListTurns, oldest turn first.
type TurnPage struct {
	Turns     []Turn
	NextToken string
}
