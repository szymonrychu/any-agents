package kagent

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The typed errors of the client. Every error a Client returns wraps exactly one of them, or is
// the caller's own context error.
var (
	// ErrSlotsFull says no worker has room for the session: the router answered 503 or
	// RESOURCE_EXHAUSTED. Nothing was started; retry later.
	ErrSlotsFull = errors.New("kagent: no worker has room")
	// ErrNotAccepted says kagent did not take the message and never will under this attempt: the
	// same message id can be sent again safely.
	ErrNotAccepted = errors.New("kagent: message not accepted")
	// ErrBusy says the session runs a turn or another lifecycle operation, so the request
	// conflicts with it.
	ErrBusy = errors.New("kagent: session busy")
	// ErrSessionGone says the session, task or agent does not exist (also after idle expiry, and
	// for another user's session).
	ErrSessionGone = errors.New("kagent: session or task not found")
	// ErrUnavailable says kagent could not answer in time or at all; the effect of the call is
	// unknown unless the method says otherwise.
	ErrUnavailable = errors.New("kagent: unavailable")
	// ErrInvalid says the request cannot succeed as it is: bad input, no permission, a
	// precondition that retrying does not change.
	ErrInvalid = errors.New("kagent: invalid request")
)

// grpcErr maps the error of a gRPC call to the typed errors. The caller's own context errors pass
// through untouched.
func grpcErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	st, ok := status.FromError(err)
	if !ok {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	var base error
	switch st.Code() {
	case codes.NotFound:
		base = ErrSessionGone
	case codes.ResourceExhausted:
		base = ErrSlotsFull
	case codes.Aborted:
		base = ErrBusy
	case codes.InvalidArgument, codes.PermissionDenied, codes.Unauthenticated, codes.FailedPrecondition,
		codes.AlreadyExists, codes.OutOfRange, codes.Unimplemented:
		base = ErrInvalid
	default: // Unavailable, DeadlineExceeded, Internal, Unknown, DataLoss, Canceled
		base = ErrUnavailable
	}
	return fmt.Errorf("%w: %s: %s", base, st.Code(), st.Message())
}
