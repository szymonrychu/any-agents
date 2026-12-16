package kagent

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"

	"github.com/a2aproject/a2a-go/v2/a2a"

	kagenta2a "github.com/kagent-dev/kagent/go/api/a2a"
)

// Subscribe streams the events of a turn: its task as it is now, then every update, until the
// turn ends or waits for an answer (a turn that already did gets its task alone). There is no
// event cursor: after an error the caller reconnects and replaces what it knows with the task it
// gets first. Leaving the loop early closes the stream.
func (c *Client) Subscribe(ctx context.Context, session, taskID string) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		agent, err := c.agentOfSession(ctx, session)
		if err != nil {
			yield(nil, err)
			return
		}
		cl, err := c.a2aClient(ctx, agent)
		if err != nil {
			yield(nil, err)
			return
		}
		sctx, cancel := context.WithCancel(ctx)
		defer cancel()
		note := &httpNote{}
		for ev, err := range cl.SubscribeToTask(c.callCtx(sctx, note), &a2a.SubscribeToTaskRequest{ID: a2a.TaskID(taskID)}) {
			if err != nil {
				yield(nil, a2aErr(ctx, note, err, false))
				return
			}
			if !yield(ev, nil) {
				return
			}
		}
	}
}

// AnswerQuestion gives the answers to the questions a turn waits on, one list of choices per
// question. turn is the waiting turn as GetTurn or Subscribe returned it. A repeated call is
// refused with ErrBusy once kagent took an answer; when the answer to the call was lost, the task
// is read before anything else: a task that moved on took the answer (Accepted), one that still
// waits on the same question did not (Unknown).
func (c *Client) AnswerQuestion(ctx context.Context, session string, turn Turn, messageID string, answers [][]string) (ContinueResult, error) {
	if turn.Ask == nil || turn.Ask.Kind != AskQuestion {
		return ContinueResult{}, fmt.Errorf("%w: the turn waits for no question", ErrInvalid)
	}
	req := &kagenta2a.AskUserRequest{Type: kagenta2a.HITLTypeAskUserRequest, ID: turn.Ask.ID}
	for _, q := range turn.Ask.Questions {
		req.Questions = append(req.Questions, kagenta2a.HITLQuestion{Question: q.Text, Choices: q.Choices, Multiple: q.Multiple})
	}
	resp := &kagenta2a.AskUserResponse{Type: kagenta2a.HITLTypeAskUserResponse, ID: turn.Ask.ID}
	var text []string
	for _, a := range answers {
		resp.Answers = append(resp.Answers, kagenta2a.AskUserAnswer{Answer: a})
		text = append(text, strings.Join(a, ", "))
	}
	if err := kagenta2a.ValidateAskUserResponse(req, resp); err != nil {
		return ContinueResult{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return c.answer(ctx, session, turn, messageID, strings.Join(text, "; "), resp)
}

// ApprovalDecision is the decision on one tool call of an approval request.
type ApprovalDecision struct {
	// ID is the id of the tool in Approval.ID.
	ID       string
	Approved bool
	// Reason is why a call was rejected; the model is told. Only for a rejection.
	Reason string
}

// AnswerToolApproval decides every tool call a turn waits on, each exactly once. See AnswerQuestion
// for the outcomes.
func (c *Client) AnswerToolApproval(ctx context.Context, session string, turn Turn, messageID string, decisions []ApprovalDecision) (ContinueResult, error) {
	if turn.Ask == nil || turn.Ask.Kind != AskApproval {
		return ContinueResult{}, fmt.Errorf("%w: the turn waits for no approval", ErrInvalid)
	}
	req := &kagenta2a.ToolApprovalRequest{Type: kagenta2a.HITLTypeToolApprovalRequest}
	for _, a := range turn.Ask.Approvals {
		req.Tools = append(req.Tools, kagenta2a.HITLTool{ID: a.ID, CallID: a.CallID, Name: a.Name, Args: a.Args})
	}
	resp := &kagenta2a.ToolApprovalResponse{Type: kagenta2a.HITLTypeToolApprovalResponse}
	approved, rejected := 0, 0
	for _, d := range decisions {
		resp.Approvals = append(resp.Approvals, kagenta2a.ToolApproval{ID: d.ID, Approved: d.Approved, RejectionReason: d.Reason})
		if d.Approved {
			approved++
		} else {
			rejected++
		}
	}
	if err := kagenta2a.ValidateToolApprovalResponse(req, resp); err != nil {
		return ContinueResult{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return c.answer(ctx, session, turn, messageID, fmt.Sprintf("%d approved, %d rejected", approved, rejected), resp)
}

// answer sends a HITL response to the waiting task.
func (c *Client) answer(ctx context.Context, session string, turn Turn, messageID, text string, payload any) (ContinueResult, error) {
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
	m := &a2a.Message{
		ID: messageID, Role: a2a.MessageRoleUser, TaskID: a2a.TaskID(turn.ID), ContextID: session,
		Parts: a2a.ContentParts{a2a.NewTextPart(text)},
	}
	if err := kagenta2a.AttachHITL(m, payload); err != nil {
		return ContinueResult{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	tr, err := c.sendMessage(ctx, agent, m)
	switch {
	case err == nil:
		return ContinueResult{Outcome: OutcomeAccepted, Turn: tr}, nil
	case ctx.Err() != nil:
		return ContinueResult{Outcome: OutcomeUnknown}, err
	case isUnclear(err):
		// kagent does not dedupe an answer to a task by id: ask the task what became of it.
		now, gerr := c.GetTurn(ctx, session, turn.ID)
		if gerr == nil && (now.State != StateInputRequired || now.Ask == nil || now.Ask.ID != turn.Ask.ID) {
			return ContinueResult{Outcome: OutcomeAccepted, Turn: now}, nil
		}
		return ContinueResult{Outcome: OutcomeUnknown}, err
	}
	return c.outcome(session, tr, err)
}

// isUnclear says that the answer to a send was lost: nothing is known about its effect.
func isUnclear(err error) bool { return errors.Is(err, ErrUnavailable) }
