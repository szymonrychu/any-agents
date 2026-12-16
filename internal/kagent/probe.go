package kagent

import (
	"context"
	"errors"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/google/uuid"
)

// Probe asks kagent about a session and a turn that do not exist, the two questions every watch of a
// session needs answered. Nil says that kagent answers about sessions in general, so that a call
// about one session that fails says something about that session. The answer about the session must
// be "not found": a kagent that refuses the login, or has lost its own database, answers nobody. The
// turn is asked of every agent at once, and one that answers about the task, found or not found, is enough: any refusal is an outage.
func (c *Client) Probe(ctx context.Context, agents []AgentRef) error {
	nobody := uuid.NewString()
	if _, err := c.GetSession(ctx, nobody); err != nil && !errors.Is(err, ErrSessionGone) {
		return err
	}
	if len(agents) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	answers := make(chan error, len(agents))
	for _, a := range agents {
		go func() {
			_, err := call(c, ctx, a, c.cfg.CallTimeout, false, func(ctx context.Context, cl *a2aclient.Client) (*a2a.Task, error) {
				return cl.GetTask(ctx, &a2a.GetTaskRequest{ID: a2a.TaskID(nobody)})
			})
			if ctx.Err() == nil && (err == nil || errors.Is(err, ErrSessionGone)) {
				err = nil
			}
			answers <- err
		}()
	}
	var err error
	for range agents {
		if err = <-answers; err == nil {
			return nil
		}
	}
	return err
}
