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
	ApprovalForge    ApprovalKind = "forge"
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

// ForgeOption is one more argument of a forge call that changes its result, as plain text.
type ForgeOption struct {
	Name  string `json:"name" jsonschema:"the argument"`
	Value string `json:"value" jsonschema:"its value as text"`
}

// ForgeCall is a call that opens or merges a pull request or merge request and waits for a person. The agent
// repeats the call after the approval; one approval lets exactly one identical call pass.
type ForgeCall struct {
	Agent      AgentRef      `json:"agent" jsonschema:"the agent that calls"`
	Server     string        `json:"server" jsonschema:"the tool server the call goes to"`
	Tool       string        `json:"tool" jsonschema:"the tool"`
	Action     string        `json:"action" jsonschema:"open for a new pull request or merge request, merge for a merge"`
	Repository string        `json:"repository" jsonschema:"owner/name on the forge"`
	Number     string        `json:"number,omitempty" jsonschema:"number of the pull request or merge request, for a merge"`
	Head       string        `json:"head,omitempty" jsonschema:"head branch, for a new one"`
	Base       string        `json:"base,omitempty" jsonschema:"base branch: the target of a new one, or the one a merge goes to now"`
	Title      string        `json:"title,omitempty" jsonschema:"title of the pull request or merge request"`
	Options    []ForgeOption `json:"options,omitempty" jsonschema:"the other arguments that change the result, for example the merge method; show them next to the title"`
	Text       string        `json:"text,omitempty" jsonschema:"its description, or the commit message of the merge"`
	Link       string        `json:"link,omitempty" jsonschema:"address of the pull request, merge request or branch on the forge, empty when the repository is not known"`
	HeadSHA    string        `json:"head_sha,omitempty" jsonschema:"the head commit the gate read at the forge; empty when it is not known"`
	Approvable bool          `json:"approvable" jsonschema:"false for a merge whose head commit is not known: deciding it answers conflict"`
	Checks     string        `json:"checks" jsonschema:"the checks at the forge for that head commit: passed, failed, running or unknown"`
	Note       string        `json:"note,omitempty" jsonschema:"what the person must know, for example that the head is not known"`
	ExpiresAt  *time.Time    `json:"expires_at,omitempty" jsonschema:"when the approval or the refusal stops counting"`
	UsedAt     *time.Time    `json:"used_at,omitempty" jsonschema:"when the approved call passed"`
}

// Approval is something that waits for a person.
type Approval struct {
	ID        string        `json:"id" jsonschema:"approval id"`
	Kind      ApprovalKind  `json:"kind" jsonschema:"push, tool, question or forge"`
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
	Forge     *ForgeCall    `json:"forge,omitempty" jsonschema:"the call, for a forge approval"`
}

// ApprovalListIn filters approvals.
type ApprovalListIn struct {
	ops.Page
	State     ApprovalState `json:"state,omitempty" jsonschema:"only approvals in this state"`
	Kind      ApprovalKind  `json:"kind,omitempty" jsonschema:"only approvals of this kind"`
	SessionID string        `json:"session_id,omitempty" jsonschema:"only approvals of this session"`
	ProjectID string        `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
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
