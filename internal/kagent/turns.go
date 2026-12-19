package kagent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/google/uuid"

	kagenta2a "github.com/kagent-dev/kagent/go/api/a2a"
)

// reservedPrefix is the message id prefix of kagent's own scheduler; kagent refuses it.
const reservedPrefix = "scheduled-run/"

func checkMessage(messageID, text string) error {
	switch {
	case messageID == "" || len(messageID) > 256:
		return fmt.Errorf("%w: message id must be 1 to 256 characters", ErrInvalid)
	case strings.HasPrefix(messageID, reservedPrefix):
		return fmt.Errorf("%w: message id prefix %q is reserved", ErrInvalid, reservedPrefix)
	case text == "":
		return fmt.Errorf("%w: empty message", ErrInvalid)
	}
	return nil
}

func checkSession(session string) error {
	if _, err := uuid.Parse(session); err != nil {
		return fmt.Errorf("%w: session id is not a uuid", ErrInvalid)
	}
	return nil
}

// toTurn reads a task. A state this client does not know becomes StateUnknown; the raw task is in
// Turn.Task.
func toTurn(w *a2a.Task) Turn {
	t := Turn{ID: string(w.ID), SessionID: w.ContextID, State: StateUnknown, Task: w}
	if s, ok := states[w.Status.State]; ok {
		t.State = s
	}
	if w.Status.Timestamp != nil {
		t.At = *w.Status.Timestamp
	}
	if m := w.Status.Message; m != nil {
		var parts []string
		for _, p := range m.Parts {
			if txt := p.Text(); txt != "" {
				parts = append(parts, txt)
			}
		}
		t.Message = strings.Join(parts, "\n")
		if t.State == StateInputRequired {
			t.Ask = parseAsk(m)
		}
	}
	return t
}

// parseAsk reads the question or the approval request of a status message.
func parseAsk(m *a2a.Message) *Ask {
	if q, err := kagenta2a.ParseAskUserRequest(m); err == nil && q != nil {
		a := &Ask{ID: q.ID, Kind: AskQuestion}
		for _, x := range q.Questions {
			a.Questions = append(a.Questions, Question{Text: x.Question, Choices: x.Choices, Multiple: x.Multiple})
		}
		return a
	}
	if r, err := kagenta2a.ParseToolApprovalRequest(m); err == nil && r != nil {
		tools := r.Tools
		if r.Nested != nil {
			tools = r.Nested.Tools
		}
		a := &Ask{Kind: AskApproval}
		ids := make([]string, 0, len(tools))
		for _, t := range tools {
			a.Approvals = append(a.Approvals, Approval{ID: t.ID, CallID: t.CallID, Name: t.Name, Args: t.Args})
			ids = append(ids, t.ID)
		}
		// The request has no id of its own; the ids of its tools say which request it is.
		a.ID = "approval:" + strings.Join(ids, ",")
		return a
	}
	return nil
}

// agentOfSession returns the agent of a session, which kagent pins for the life of the session.
func (c *Client) agentOfSession(ctx context.Context, session string) (AgentRef, error) {
	if err := checkSession(session); err != nil {
		return AgentRef{}, err
	}
	c.mu.Lock()
	a, ok := c.agentOf[session]
	c.mu.Unlock()
	if ok {
		return a, nil
	}
	s, err := c.GetSession(ctx, session)
	if err != nil {
		return AgentRef{}, err
	}
	c.remember(session, s.Agent)
	return s.Agent, nil
}

func (c *Client) remember(session string, a AgentRef) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.agentOf) >= maxRemembered {
		clear(c.agentOf)
	}
	c.agentOf[session] = a
}

func (c *Client) forget(session string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.agentOf, session)
}

// sendMessage sends m to the agent under the send timeout.
func (c *Client) sendMessage(ctx context.Context, a AgentRef, m *a2a.Message) (Turn, error) {
	// The send waits for a free worker for up to the send timeout; kagent answers after about 60 s.
	res, err := call(c, ctx, a, c.cfg.SendTimeout, true, func(ctx context.Context, cl *a2aclient.Client) (a2a.SendMessageResult, error) {
		return cl.SendMessage(ctx, &a2a.SendMessageRequest{Message: m, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	})
	if err != nil {
		return Turn{}, err
	}
	task, ok := res.(*a2a.Task)
	if !ok {
		return Turn{}, fmt.Errorf("%w: the answer holds no task", ErrUnavailable)
	}
	return toTurn(task), nil
}

// StartTurn sends the first message of a conversation: no context, so kagent makes the session.
// The same messageID never starts a second session or turn, so after any error but ErrInvalid the
// call can be repeated unchanged. A sessionName is set after the send; if that fails the turn is
// still started and Started.RenameErr says so.
func (c *Client) StartTurn(ctx context.Context, agent AgentRef, messageID, text, sessionName string) (Started, error) {
	if err := agent.validate(); err != nil {
		return Started{}, err
	}
	if err := checkMessage(messageID, text); err != nil {
		return Started{}, err
	}
	tr, err := c.sendMessage(ctx, agent, &a2a.Message{ID: messageID, Role: a2a.MessageRoleUser, Parts: a2a.ContentParts{a2a.NewTextPart(text)}})
	if err != nil {
		return Started{}, err
	}
	c.remember(tr.SessionID, agent)
	st := Started{SessionID: tr.SessionID, TaskID: tr.ID, Turn: tr}
	if sessionName != "" {
		_, st.RenameErr = c.RenameSession(ctx, tr.SessionID, sessionName)
	}
	return st, nil
}

// ContinueTurn sends a message to a session. kagent dedupes every message that opens a task, in a
// new and in an existing session, by its id: the same id and text return the saved task and
// never start a second one, the same id with other text is ErrInvalid. So a send whose answer was
// lost is simply sent again with the same id, once here, and the caller can repeat the whole call
// the same way, also after a restart of this service or of its caller: no state is kept in memory.
// The outcome is Accepted, NotAccepted (nothing started; the same id can be sent again), Busy (the
// session runs a turn) or Unknown (the answer was lost twice or the caller's context ended; send
// again with the same id). The error is nil for Accepted and wraps ErrNotAccepted, ErrBusy,
// ErrSlotsFull (NotAccepted), or ErrUnavailable (Unknown); ErrSessionGone and ErrInvalid come
// with no outcome.
func (c *Client) ContinueTurn(ctx context.Context, session, messageID, text string) (ContinueResult, error) {
	if err := checkSession(session); err != nil {
		return ContinueResult{}, err
	}
	if err := checkMessage(messageID, text); err != nil {
		return ContinueResult{}, err
	}
	agent, err := c.agentOfSession(ctx, session)
	if err != nil {
		return ContinueResult{}, err
	}
	msg := &a2a.Message{ID: messageID, Role: a2a.MessageRoleUser, ContextID: session, Parts: a2a.ContentParts{a2a.NewTextPart(text)}}
	tr, err := c.sendMessage(ctx, agent, msg)
	if errors.Is(err, ErrUnavailable) && ctx.Err() == nil {
		tr, err = c.sendMessage(ctx, agent, msg) // the same id: a taken message returns its task
	}
	return c.outcome(session, tr, err)
}

// outcome turns the answer of a send into a result.
func (c *Client) outcome(session string, tr Turn, err error) (ContinueResult, error) {
	switch {
	case err == nil:
		return ContinueResult{Outcome: OutcomeAccepted, Turn: tr}, nil
	case errors.Is(err, ErrNotAccepted), errors.Is(err, ErrSlotsFull):
		return ContinueResult{Outcome: OutcomeNotAccepted}, err
	case errors.Is(err, ErrBusy):
		return ContinueResult{Outcome: OutcomeBusy}, err
	case errors.Is(err, ErrSessionGone):
		c.forget(session)
		return ContinueResult{}, err
	case errors.Is(err, ErrInvalid):
		return ContinueResult{}, err
	}
	return ContinueResult{Outcome: OutcomeUnknown}, err
}

func (c *Client) listTasks(ctx context.Context, agent AgentRef, session, token string, size int, history, artifacts bool) (*a2a.ListTasksResponse, error) {
	req := &a2a.ListTasksRequest{ContextID: session, PageSize: size, PageToken: token, IncludeArtifacts: artifacts}
	if !history {
		none := 0
		req.HistoryLength = &none
	}
	res, err := call(c, ctx, agent, c.cfg.CallTimeout, false, func(ctx context.Context, cl *a2aclient.Client) (*a2a.ListTasksResponse, error) {
		return cl.ListTasks(ctx, req)
	})
	if err != nil && errors.Is(err, ErrSessionGone) {
		c.forget(session)
	}
	return res, err
}

// GetTurn returns the stored state of a turn with its whole history and artifacts.
func (c *Client) GetTurn(ctx context.Context, session, taskID string) (Turn, error) {
	agent, err := c.agentOfSession(ctx, session)
	if err != nil {
		return Turn{}, err
	}
	task, err := call(c, ctx, agent, c.cfg.CallTimeout, false, func(ctx context.Context, cl *a2aclient.Client) (*a2a.Task, error) {
		return cl.GetTask(ctx, &a2a.GetTaskRequest{ID: a2a.TaskID(taskID)})
	})
	if err != nil {
		return Turn{}, err
	}
	return toTurn(task), nil
}

// ListTurns returns a page of the turns of a session, oldest first, with their artifacts.
func (c *Client) ListTurns(ctx context.Context, session string, o ListTurnsOptions) (TurnPage, error) {
	agent, err := c.agentOfSession(ctx, session)
	if err != nil {
		return TurnPage{}, err
	}
	size := o.Limit
	if size == 0 {
		size = 50
	}
	if size < 1 || size > 100 {
		return TurnPage{}, fmt.Errorf("%w: page size must be 1 to 100", ErrInvalid)
	}
	res, err := c.listTasks(ctx, agent, session, o.PageToken, size, !o.NoHistory, true)
	if err != nil {
		return TurnPage{}, err
	}
	page := TurnPage{NextToken: res.NextPageToken}
	for _, w := range res.Tasks {
		page.Turns = append(page.Turns, toTurn(w))
	}
	return page, nil
}

// CancelTurn stops a turn. A second cancel is harmless.
func (c *Client) CancelTurn(ctx context.Context, session, taskID string) error {
	_, err := c.cancelTurn(ctx, session, taskID)
	return err
}

// cancelTurn is CancelTurn with the turn as kagent answered it.
func (c *Client) cancelTurn(ctx context.Context, session, taskID string) (Turn, error) {
	agent, err := c.agentOfSession(ctx, session)
	if err != nil {
		return Turn{}, err
	}
	task, err := call(c, ctx, agent, c.cfg.CallTimeout, false, func(ctx context.Context, cl *a2aclient.Client) (*a2a.Task, error) {
		return cl.CancelTask(ctx, &a2a.CancelTaskRequest{ID: a2a.TaskID(taskID)})
	})
	if err != nil {
		return Turn{}, err
	}
	return toTurn(task), nil
}

// Change is the newest status change of a turn of a session: when it was and the state it put the
// turn in.
type Change struct {
	At    time.Time
	State State
}

// ChangedSessions lists the sessions of an agent that have a turn whose status changed after the time,
// each with the newest such change; it asks the agent for its tasks without their history.
func (c *Client) ChangedSessions(ctx context.Context, agent AgentRef, after time.Time) (map[string]Change, error) {
	none := 0
	req := &a2a.ListTasksRequest{PageSize: 100, HistoryLength: &none}
	if !after.IsZero() {
		req.StatusTimestampAfter = &after
	}
	out := map[string]Change{}
	for {
		res, err := call(c, ctx, agent, c.cfg.CallTimeout, false, func(ctx context.Context, cl *a2aclient.Client) (*a2a.ListTasksResponse, error) {
			return cl.ListTasks(ctx, req)
		})
		if err != nil {
			return nil, err
		}
		for _, t := range res.Tasks {
			if t.Status.Timestamp != nil && t.Status.Timestamp.After(out[string(t.ContextID)].At) {
				out[string(t.ContextID)] = Change{At: *t.Status.Timestamp, State: toTurn(t).State}
			}
		}
		if req.PageToken = res.NextPageToken; req.PageToken == "" {
			return out, nil
		}
	}
}
