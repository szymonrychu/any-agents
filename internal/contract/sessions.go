package contract

import (
	"time"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// SessionState is what a session is doing.
type SessionState string

// The session states.
const (
	SessionIdle            SessionState = "idle"
	SessionWorking         SessionState = "working"
	SessionWaitingInput    SessionState = "waiting_input"
	SessionWaitingApproval SessionState = "waiting_approval"
	SessionStalled         SessionState = "stalled"
	SessionCrashed         SessionState = "crashed"
	SessionFailed          SessionState = "failed"
	SessionDeleted         SessionState = "deleted"
)

// ItemRole says who an item is from.
type ItemRole string

// The item roles.
const (
	ItemFromUser   ItemRole = "user"
	ItemFromAgent  ItemRole = "agent"
	ItemFromSystem ItemRole = "system"
)

// ItemKind says what an item is.
type ItemKind string

// The item kinds.
const (
	ItemText       ItemKind = "text"
	ItemThought    ItemKind = "thought"
	ItemToolCall   ItemKind = "tool_call"
	ItemToolResult ItemKind = "tool_result"
	ItemStatus     ItemKind = "status"
	ItemError      ItemKind = "error"
)

// Disposition says what happened to a message sent to a session.
type Disposition string

// The dispositions.
const (
	Delivered  Disposition = "delivered"
	AfterTurn  Disposition = "after_turn"
	QueuedSend Disposition = "queued"
)

// Activity is what a working session is doing right now.
type Activity struct {
	Kind  string    `json:"kind" jsonschema:"thinking, writing or tool"`
	Text  string    `json:"text,omitempty" jsonschema:"a short text of the activity"`
	Tool  string    `json:"tool,omitempty" jsonschema:"the tool being run"`
	Since time.Time `json:"since" jsonschema:"when it began"`
}

// Session is one kagent session.
type Session struct {
	ID               string        `json:"id" jsonschema:"session id"`
	Name             string        `json:"name" jsonschema:"display name, editable"`
	Agent            AgentRef      `json:"agent" jsonschema:"the agent of the session"`
	State            SessionState  `json:"state" jsonschema:"what the session is doing"`
	RunID            string        `json:"run_id,omitempty" jsonschema:"the run that started it"`
	ParentSessionID  string        `json:"parent_session_id,omitempty" jsonschema:"the session that asked for this one"`
	RootSessionID    string        `json:"root_session_id" jsonschema:"the top of its tree; its own id for a root"`
	Project          string        `json:"project,omitempty" jsonschema:"the project it is grouped under"`
	ProjectID        string        `json:"project_id,omitempty" jsonschema:"the project the session is bound to"`
	Creator          Actor         `json:"creator" jsonschema:"who created it"`
	CreatedAt        time.Time     `json:"created_at" jsonschema:"creation time"`
	LastActivityAt   time.Time     `json:"last_activity_at" jsonschema:"last time anything happened in it"`
	CurrentActivity  *Activity     `json:"current_activity,omitempty" jsonschema:"what it is doing now, while working"`
	PendingApprovals int           `json:"pending_approvals" jsonschema:"approvals that wait for a person"`
	Changes          int           `json:"changes" jsonschema:"changes it proposed"`
	ChildCount       int           `json:"child_count" jsonschema:"sessions it started"`
	Archived         bool          `json:"archived" jsonschema:"hidden from the default lists"`
	Cause            Cause         `json:"cause,omitempty" jsonschema:"why it crashed or failed, or stopped when a person or a helper stopped it"`
	Rooms            []SessionRoom `json:"rooms,omitempty" jsonschema:"the any-messages rooms it sits in, in session_get only"`
}

// SessionRoom is an any-messages room that a session shares with the session that started it and its other children.
type SessionRoom struct {
	Name  string `json:"name" jsonschema:"the channel name in any-messages"`
	Role  string `json:"role" jsonschema:"parent for the session that started the others, child for one it started"`
	State string `json:"state" jsonschema:"pending, open, archiving or archived"`
}

// Subagent is a subagent run inside a session.
type Subagent struct {
	ID        string     `json:"id" jsonschema:"subagent id"`
	Name      string     `json:"name" jsonschema:"subagent name"`
	State     string     `json:"state" jsonschema:"running or done"`
	StartedAt time.Time  `json:"started_at" jsonschema:"start time"`
	EndedAt   *time.Time `json:"ended_at,omitempty" jsonschema:"end time"`
}

// SessionNode is a session with the sessions it started. Its schema is
// recursive and is defined by hand in schemas.go.
type SessionNode struct {
	Session
	Children  []SessionNode `json:"children,omitempty" jsonschema:"the sessions it started"`
	Subagents []Subagent    `json:"subagents" jsonschema:"its subagents"`
}

// SessionGroup is one group of the session tree.
type SessionGroup struct {
	Key      string        `json:"key" jsonschema:"the project, else the agent, that groups the sessions"`
	Kind     string        `json:"kind" jsonschema:"project or agent"`
	Sessions []SessionNode `json:"sessions" jsonschema:"the root sessions of the group"`
}

// ToolCall is the tool part of an item.
type ToolCall struct {
	CallID  string         `json:"call_id" jsonschema:"id that ties a result to its call"`
	Name    string         `json:"name" jsonschema:"tool name"`
	Title   string         `json:"title,omitempty" jsonschema:"short description of the call"`
	Input   map[string]any `json:"input,omitempty" jsonschema:"arguments of the call"`
	Output  string         `json:"output,omitempty" jsonschema:"the result as text"`
	IsError bool           `json:"is_error" jsonschema:"the call failed"`
}

// Item is one entry of a session transcript.
type Item struct {
	Seq          int64     `json:"seq" jsonschema:"position in the transcript, grows by one"`
	ID           string    `json:"id" jsonschema:"item id"`
	TurnID       string    `json:"turn_id" jsonschema:"the turn it belongs to"`
	At           time.Time `json:"at" jsonschema:"when it happened"`
	Role         ItemRole  `json:"role" jsonschema:"who it is from"`
	Kind         ItemKind  `json:"kind" jsonschema:"what it is"`
	Text         string    `json:"text,omitempty" jsonschema:"the text, for text, thought, status and error"`
	Tool         *ToolCall `json:"tool,omitempty" jsonschema:"the call, for tool_call and tool_result"`
	ParentItemID string    `json:"parent_item_id,omitempty" jsonschema:"the item this one belongs under"`
	SubagentID   string    `json:"subagent_id,omitempty" jsonschema:"the subagent that produced it"`
	Truncated    bool      `json:"truncated" jsonschema:"the text or output was cut"`
}

// Delta is a streamed piece of an item that is not stored.
type Delta struct {
	TurnID string `json:"turn_id" jsonschema:"the turn"`
	ItemID string `json:"item_id" jsonschema:"the item being written"`
	Text   string `json:"text" jsonschema:"the text to append"`
}

// Agent is a kagent Agent as the console sees it.
type Agent struct {
	Namespace string    `json:"namespace" jsonschema:"Kubernetes namespace of the Agent"`
	Name      string    `json:"name" jsonschema:"name of the Agent"`
	Ready     bool      `json:"ready" jsonschema:"the Agent is ready to take work"`
	Reason    string    `json:"reason,omitempty" jsonschema:"why it is not ready"`
	Harness   string    `json:"harness,omitempty" jsonschema:"the harness it runs on"`
	Pool      string    `json:"pool,omitempty" jsonschema:"the worker pool it runs in"`
	Model     string    `json:"model,omitempty" jsonschema:"the model config it uses"`
	Warnings  []string  `json:"warnings" jsonschema:"things that are likely to go wrong with it"`
	Live      AgentLive `json:"live" jsonschema:"what it does right now"`
}

// AgentLive counts what an agent does now.
type AgentLive struct {
	Sessions int `json:"sessions" jsonschema:"live sessions"`
	Running  int `json:"running" jsonschema:"runs running"`
	Queued   int `json:"queued" jsonschema:"runs queued"`
}

// AgentListIn lists agents.
type AgentListIn struct {
	ops.Page
	ProjectID string `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// SessionListIn filters sessions.
type SessionListIn struct {
	ops.Page
	Agent     string       `json:"agent,omitempty" jsonschema:"only sessions of this agent, as namespace/name"`
	State     SessionState `json:"state,omitempty" jsonschema:"only sessions in this state"`
	RootOnly  bool         `json:"root_only,omitempty" jsonschema:"only sessions that no other session started"`
	Archived  bool         `json:"archived,omitempty" jsonschema:"include archived sessions"`
	Since     time.Time    `json:"since,omitempty" jsonschema:"only sessions with activity at or after this time"`
	After     time.Time    `json:"after,omitempty" jsonschema:"only sessions with activity after this time, not at it"`
	Oldest    bool         `json:"oldest,omitempty" jsonschema:"oldest activity first; page on with next_cursor, and when it is empty ask for later changes with after set to the last_activity_at of the last session"`
	ProjectID string       `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// SessionSearchIn searches the transcripts.
type SessionSearchIn struct {
	ops.Page
	Query     string    `json:"query,omitempty" jsonschema:"text to find in the items, case insensitive, at most 200 characters; required unless tool is set"`
	Tool      string    `json:"tool,omitempty" jsonschema:"only tool calls of this tool: its exact name, or a prefix when it ends with * or _; at most 128 characters"`
	Agent     string    `json:"agent,omitempty" jsonschema:"only sessions of this agent, as namespace/name"`
	Since     time.Time `json:"since,omitempty" jsonschema:"only items at or after this time"`
	ProjectID string    `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// SessionToolStatsIn selects the tool calls to count.
type SessionToolStatsIn struct {
	Agent     string    `json:"agent,omitempty" jsonschema:"only sessions of this agent, as namespace/name"`
	Since     time.Time `json:"since" jsonschema:"only tool calls at or after this time"`
	ProjectID string    `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// ToolCount is how often one tool was called.
type ToolCount struct {
	Name  string `json:"name" jsonschema:"tool name"`
	Count int    `json:"count" jsonschema:"tool calls"`
}

// ToolSequence is a run of tool calls that followed each other in a session.
type ToolSequence struct {
	Tools      []string `json:"tools" jsonschema:"the tool names in call order, 2 to 4"`
	Count      int      `json:"count" jsonschema:"how often the run happened"`
	SessionIDs []string `json:"session_ids" jsonschema:"up to 5 sessions it happened in"`
}

// SessionToolStats is the tool calls of the sessions in a period.
type SessionToolStats struct {
	Tools     []ToolCount    `json:"tools" jsonschema:"calls per tool, most called first"`
	Sequences []ToolSequence `json:"sequences" jsonschema:"the 20 most frequent runs of 2 to 4 consecutive tool calls, longest first among equals"`
}

// SessionHit is one transcript item that matched a search.
type SessionHit struct {
	SessionID   string    `json:"session_id" jsonschema:"session id"`
	Agent       AgentRef  `json:"agent" jsonschema:"the agent of the session"`
	SessionName string    `json:"session_name" jsonschema:"display name of the session"`
	ItemID      string    `json:"item_id" jsonschema:"item id"`
	Seq         int64     `json:"seq" jsonschema:"position of the item in the transcript"`
	At          time.Time `json:"at" jsonschema:"when the item happened"`
	Role        ItemRole  `json:"role" jsonschema:"who the item is from"`
	Kind        ItemKind  `json:"kind" jsonschema:"what the item is"`
	Snippet     string    `json:"snippet" jsonschema:"the text around the match, masked, at most 300 characters"`
}

// SessionTreeIn selects the session tree.
type SessionTreeIn struct {
	Agent     string   `json:"agent,omitempty" jsonschema:"only sessions of this agent, as namespace/name"`
	Active    bool     `json:"active,omitempty" jsonschema:"only trees that have a session that is not idle"`
	Roots     []string `json:"roots,omitempty" jsonschema:"only the trees under these root sessions, archived ones included"`
	ProjectID string   `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// SessionTree is the nested sessions in groups.
type SessionTree struct {
	Groups []SessionGroup `json:"groups" jsonschema:"groups by project, else by agent"`
}

// SessionIDIn addresses one session.
type SessionIDIn struct {
	ID string `json:"id" jsonschema:"session id"`
}

// SessionItemsIn reads a transcript.
type SessionItemsIn struct {
	ID     string    `json:"id" jsonschema:"session id"`
	After  string    `json:"after,omitempty" jsonschema:"return items after this seq, oldest first (the next_cursor of the previous call); an empty page gives back this value"`
	Before string    `json:"before,omitempty" jsonschema:"return the newest items before this seq, oldest first; ask the older page with the seq of the first item returned; fewer items than limit means the start is reached"`
	Tail   bool      `json:"tail,omitempty" jsonschema:"return the newest page, oldest first; on an empty transcript next_cursor is 0, so after works from there"`
	Limit  ops.Limit `json:"limit,omitempty" jsonschema:"page size, 1 to 200 (default 50)"`
	Wait   string    `json:"wait,omitempty" jsonschema:"long poll: wait up to this duration (at most 30s) for a new item; only with after or with none of after, before and tail"`
}

// SessionSendIn sends a message to a session.
type SessionSendIn struct {
	ID             string `json:"id" jsonschema:"session id"`
	Text           string `json:"text" jsonschema:"the message"`
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"client generated; kept 24 h, the same key and input sends once"`
	Lane           string `json:"lane,omitempty" jsonschema:"regular (default) or interrupt; only for a session whose harness reads a live inbox"`
}

// SessionInboxPollIn reads the inbox of the calling session.
type SessionInboxPollIn struct {
	ID   string `json:"id" jsonschema:"session id; must be the session of the calling agent"`
	Wait string `json:"wait,omitempty" jsonschema:"long poll: wait up to this duration (at most 30s) when the inbox is empty"`
}

// InboxMessage is a message waiting for the live turn of a session.
type InboxMessage struct {
	ID        string    `json:"id" jsonschema:"message id, for session_inbox_ack"`
	Text      string    `json:"text" jsonschema:"the message"`
	Lane      string    `json:"lane" jsonschema:"regular or interrupt"`
	CreatedAt time.Time `json:"created_at" jsonschema:"when it was sent"`
}

// SessionInboxPollOut lists the pending messages, oldest first.
type SessionInboxPollOut struct {
	Messages []InboxMessage `json:"messages" jsonschema:"the messages taken by this poll (now claimed), oldest first, at most 20"`
}

// SessionInboxAckIn answers one inbox message.
type SessionInboxAckIn struct {
	ID     string `json:"id" jsonschema:"session id; must be the session of the calling agent"`
	Msg    string `json:"msg" jsonschema:"message id"`
	Result string `json:"result" jsonschema:"delivered or refused"`
	Reason string `json:"reason,omitempty" jsonschema:"why it was refused; approval_pending tells the sender to send again after the approval"`
}

// SessionInboxAckOut is the state of the message after the ack.
type SessionInboxAckOut struct {
	ID     string `json:"id" jsonschema:"message id"`
	State  string `json:"state" jsonschema:"pending, claimed, delivered, refused or expired; an ack of a message that ended already answers its state"`
	Reason string `json:"reason,omitempty" jsonschema:"the reason given with a refusal"`
}

// SessionSendOut says what happened to the message.
type SessionSendOut struct {
	Disposition Disposition `json:"disposition" jsonschema:"delivered now, after the current turn, or queued as a new run"`
	RunID       string      `json:"run_id,omitempty" jsonschema:"the run that carries the message, when it was queued"`
}

// SessionInterruptIn cancels the active turn.
type SessionInterruptIn struct {
	ID              string `json:"id" jsonschema:"session id"`
	IncludeChildren bool   `json:"include_children,omitempty" jsonschema:"also stop the sessions it started"`
	Why
}

// SessionInterruptOut lists what was stopped.
type SessionInterruptOut struct {
	Stopped []string `json:"stopped" jsonschema:"ids of the sessions whose turn was cancelled"`
}

// SessionArchiveIn hides or shows a session.
type SessionArchiveIn struct {
	ID       string `json:"id" jsonschema:"session id"`
	Archived bool   `json:"archived" jsonschema:"true hides it from the default lists, false shows it again"`
}

// SessionRenameIn renames a session.
type SessionRenameIn struct {
	ID   string `json:"id" jsonschema:"session id"`
	Name string `json:"name" jsonschema:"the new display name"`
}

// SessionDeleteIn deletes a session.
type SessionDeleteIn struct {
	ID    string `json:"id" jsonschema:"session id"`
	Force bool   `json:"force,omitempty" jsonschema:"delete even when the session is working or has children"`
	Why
}
