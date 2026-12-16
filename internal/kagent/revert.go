package kagent

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
)

const (
	revertFirstDelay = 250 * time.Millisecond
	revertMaxDelay   = 5 * time.Second
)

// RevertResult is the result of RevertSession.
type RevertResult struct {
	Session Session
	// Reverted says that the runtime was crashed and is restored to its last snapshot; false says
	// the runtime was not crashed and nothing changed.
	Reverted bool
	// Attempts is how many calls it took.
	Attempts int
}

// retryable says whether the code of a failed lifecycle call asks for the same call again:
// UNAVAILABLE and DEADLINE_EXCEEDED (the effect may have happened) and ABORTED (another attempt
// or operation is active).
func retryable(err error, timedOut bool) bool {
	if timedOut {
		return true
	}
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded, codes.Aborted:
		return true
	}
	return false
}

// RevertSession restores a crashed runtime to its last snapshot, without replaying its turn: the
// turn it interrupted fails. It repeats the call after UNAVAILABLE, DEADLINE_EXCEEDED and ABORTED
// with exponential backoff (250 ms to 5 s) and jitter, each attempt under its own call timeout,
// until the caller's context ends; then the error holds the context error and the last failure.
// FAILED_PRECONDITION (the recorded actor is gone) is ErrInvalid: delete the session.
//
// The session is read first, and the answer is compared with it, so a revert whose answer was
// lost and that a retry finds done is still reported as Reverted.
func (c *Client) RevertSession(ctx context.Context, session string) (RevertResult, error) {
	before, err := c.GetSession(ctx, session)
	if err != nil {
		return RevertResult{}, err
	}
	delay := revertFirstDelay
	for attempt := 1; ; attempt++ {
		res, err, timedOut := rawRPC(c, ctx, func(ctx context.Context) (*apiv1.RevertSessionResponse, error) {
			return c.sessions.RevertSession(ctx, &apiv1.RevertSessionRequest{SessionId: session})
		})
		if err == nil {
			after := toSession(res.GetSession())
			return RevertResult{Session: after, Attempts: attempt, Reverted: changed(before, after)}, nil
		}
		last := grpcErr(err)
		if timedOut {
			last = fmt.Errorf("%w: no answer in time", ErrUnavailable)
		}
		if ctx.Err() != nil {
			return RevertResult{Attempts: attempt}, fmt.Errorf("%w: reverting: %w", ctx.Err(), last)
		}
		if !retryable(err, timedOut) {
			return RevertResult{Attempts: attempt}, last
		}
		if serr := c.sleep(ctx, c.jitter(delay)); serr != nil {
			return RevertResult{Attempts: attempt}, fmt.Errorf("%w: reverting: %w", serr, last)
		}
		delay = min(delay*2, revertMaxDelay)
	}
}

// changed says that a revert did something: the session differs from what it was.
func changed(before, after Session) bool {
	return !before.UpdatedAt.Equal(after.UpdatedAt) || before.State != after.State || before.Operation != after.Operation
}
