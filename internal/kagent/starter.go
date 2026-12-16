package kagent

import (
	"context"
	"errors"
	"fmt"

	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

// Starter is the queue.Starter over a Client: it starts the work of a run in a new session, or
// continues the session the run carries, and stops a session.
//
// Every message id is the id of an attempt (run/<id>/<attempt>). kagent dedupes a message that opens
// a task by that id, so the dispatcher resends it after a restart or a lost answer and never starts
// a second session or turn.
type Starter struct{ c *Client }

var _ queue.Starter = (*Starter)(nil)

// NewStarter returns the Starter of c.
func NewStarter(c *Client) *Starter { return &Starter{c: c} }

const maxSessionName = 100

// Start implements queue.Starter. A run without a session starts one with its prompt; a run that
// carries a session continues it, with the recovery text of the queue when it has one and its prompt
// otherwise.
func (s *Starter) Start(ctx context.Context, run queue.Run, messageID string) (queue.Started, error) {
	if run.ContinueSessionID == "" {
		agent, err := ParseAgentRef(run.Agent)
		if err != nil {
			return queue.Started{}, startErr(err)
		}
		name := []rune(transcript.Mask(run.Title))
		if len(name) > maxSessionName {
			name = name[:maxSessionName]
		}
		st, err := s.c.StartTurn(ctx, agent, messageID, run.Prompt, string(name))
		if err != nil {
			return queue.Started{}, startErr(err)
		}
		// A session that could not be named is still started; the name is cosmetic.
		return queue.Started{SessionID: st.SessionID, TurnID: st.TaskID}, nil
	}
	text := run.Prompt
	if run.ContinueMessage != "" {
		text = run.ContinueMessage
	}
	res, err := s.c.ContinueTurn(ctx, run.ContinueSessionID, messageID, text)
	if err != nil {
		return queue.Started{}, startErr(err)
	}
	return queue.Started{SessionID: res.Turn.SessionID, TurnID: res.Turn.ID}, nil
}

// startErr maps what the client says to what the dispatcher understands.
func startErr(err error) error {
	switch {
	case errors.Is(err, ErrSlotsFull):
		return fmt.Errorf("%w: %v", queue.ErrNoRoom, err)
	case errors.Is(err, ErrNotAccepted), errors.Is(err, ErrBusy):
		return fmt.Errorf("%w: %v", queue.ErrNotAccepted, err)
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrSessionGone):
		return fmt.Errorf("%w: %v", queue.ErrStartInvalid, err)
	}
	return fmt.Errorf("%w: %v", queue.ErrUnclear, err)
}

// Stop implements queue.Starter: it cancels every turn of the session that has not ended. A session
// that is gone, or whose turns have all ended, is stopped already.
func (s *Starter) Stop(ctx context.Context, _ queue.Run, sessionID string) error {
	return s.c.CancelOpenTurns(ctx, sessionID)
}

// CancelOpenTurns cancels the turns of a session that have not ended. A session that is gone has none.
func (c *Client) CancelOpenTurns(ctx context.Context, session string) error {
	token := ""
	for {
		page, err := c.ListTurns(ctx, session, ListTurnsOptions{PageToken: token, Limit: 100, NoHistory: true})
		if errors.Is(err, ErrSessionGone) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, t := range page.Turns {
			if t.State.Ended() {
				continue
			}
			if err := c.CancelTurn(ctx, session, t.ID); err != nil && !errors.Is(err, ErrSessionGone) {
				return err
			}
		}
		if token = page.NextToken; token == "" {
			return nil
		}
	}
}
