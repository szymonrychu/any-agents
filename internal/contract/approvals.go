package contract

import (
	"time"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// ApprovalKind says what is being approved.
type ApprovalKind string

// The approval kinds.
const (
	ApprovalPush     ApprovalKind = "push"
	ApprovalTool     ApprovalKind = "tool"
	ApprovalQuestion ApprovalKind = "question"
)

// ApprovalState is where an approval is.
type ApprovalState string

// The approval states.
const (
	ApprovalPending    ApprovalState = "pending"
	ApprovalApproved   ApprovalState = "approved"
	ApprovalRejected   ApprovalState = "rejected"
	ApprovalExpired    ApprovalState = "expired"
	ApprovalSuperseded ApprovalState = "superseded"
)

// Decision is what a person answers.
type Decision string

// The decisions.
const (
	DecisionApprove Decision = "approve"
	DecisionReject  Decision = "reject"
)

// ToolRequest is a tool call that waits for approval.
type ToolRequest struct {
	Name  string         `json:"name" jsonschema:"tool name"`
	Input map[string]any `json:"input,omitempty" jsonschema:"arguments of the call"`
}

// Question is a question the agent asks a person.
type Question struct {
	ID       string   `json:"id" jsonschema:"question id, used in the answers"`
	Text     string   `json:"text" jsonschema:"the question"`
	Options  []string `json:"options,omitempty" jsonschema:"suggested answers"`
	Multiple bool     `json:"multiple" jsonschema:"more than one option may be chosen"`
}

// Answer answers one question.
type Answer struct {
	QuestionID string   `json:"question_id" jsonschema:"the question answered"`
	Values     []string `json:"values" jsonschema:"the chosen options or the free text"`
}

// Approval is something that waits for a person.
type Approval struct {
	ID        string        `json:"id" jsonschema:"approval id"`
	Kind      ApprovalKind  `json:"kind" jsonschema:"push, tool or question"`
	State     ApprovalState `json:"state" jsonschema:"where it is"`
	SessionID string        `json:"session_id" jsonschema:"the session that asks"`
	RunID     string        `json:"run_id,omitempty" jsonschema:"the run of the session"`
	Title     string        `json:"title" jsonschema:"what is asked"`
	CreatedAt time.Time     `json:"created_at" jsonschema:"creation time"`
	DecidedAt *time.Time    `json:"decided_at,omitempty" jsonschema:"when it was decided"`
	DecidedBy *Actor        `json:"decided_by,omitempty" jsonschema:"who decided"`
	Comment   string        `json:"comment,omitempty" jsonschema:"the comment given with the decision"`
	ChangeID  string        `json:"change_id,omitempty" jsonschema:"the change, for a push"`
	Tools     []ToolRequest `json:"tools,omitempty" jsonschema:"the calls, for a tool approval"`
	Questions []Question    `json:"questions,omitempty" jsonschema:"the questions, for a question"`
}

// ApprovalListIn filters approvals.
type ApprovalListIn struct {
	ops.Page
	State     ApprovalState `json:"state,omitempty" jsonschema:"only approvals in this state"`
	Kind      ApprovalKind  `json:"kind,omitempty" jsonschema:"only approvals of this kind"`
	SessionID string        `json:"session_id,omitempty" jsonschema:"only approvals of this session"`
}

// ApprovalIDIn addresses one approval.
type ApprovalIDIn struct {
	ID string `json:"id" jsonschema:"approval id"`
}

// ApprovalDecideIn decides an approval.
type ApprovalDecideIn struct {
	ID                string   `json:"id" jsonschema:"approval id"`
	Decision          Decision `json:"decision" jsonschema:"approve or reject"`
	Comment           string   `json:"comment,omitempty" jsonschema:"sent back to the agent on a reject, together with the open review comments of the change"`
	Answers           []Answer `json:"answers,omitempty" jsonschema:"the answers, for a question"`
	ExpectedHead      string   `json:"expected_head,omitempty" jsonschema:"required for a push: must equal the change's head_sha, else conflict"`
	AcknowledgeLost   bool     `json:"acknowledge_lost,omitempty" jsonschema:"required to approve a force push of which lost.count is above 0, else conflict: the caller accepts that the branch loses those commits"`
	AcknowledgeHidden bool     `json:"acknowledge_hidden,omitempty" jsonschema:"required to approve a push of which hidden.count is above 0, else conflict: the caller accepts that parts of it are pushed that nobody could read"`
}
