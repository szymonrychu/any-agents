package kagent

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestGRPCErrMapping(t *testing.T) {
	cases := []struct {
		code codes.Code
		want error
	}{
		{codes.NotFound, ErrSessionGone},
		{codes.ResourceExhausted, ErrSlotsFull},
		{codes.Aborted, ErrBusy},
		{codes.Unavailable, ErrUnavailable},
		{codes.DeadlineExceeded, ErrUnavailable},
		{codes.Internal, ErrUnavailable},
		{codes.Unknown, ErrUnavailable},
		{codes.InvalidArgument, ErrInvalid},
		{codes.FailedPrecondition, ErrInvalid},
		{codes.AlreadyExists, ErrInvalid},
		{codes.PermissionDenied, ErrInvalid},
		{codes.Unauthenticated, ErrInvalid},
		{codes.Unimplemented, ErrInvalid},
	}
	for _, c := range cases {
		err := grpcErr(status.Error(c.code, "boom"))
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.code, err, c.want)
		}
	}
}

func TestGRPCErrKeepsContextErrorsAndNil(t *testing.T) {
	if grpcErr(nil) != nil {
		t.Fatal("nil must stay nil")
	}
	if err := grpcErr(context.Canceled); !errors.Is(err, context.Canceled) || errors.Is(err, ErrUnavailable) {
		t.Fatalf("canceled: %v", err)
	}
	if err := grpcErr(errors.New("dial tcp: refused")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("plain error: %v", err)
	}
}
