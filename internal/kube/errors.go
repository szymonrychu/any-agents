package kube

import (
	"errors"
	"net"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

const maxMessage = 500

// Safe masks the secrets of the known formats in a text and cuts it to a length that is fit for an error.
func Safe(s string) string {
	s = transcript.Mask(s)
	if len(s) > maxMessage {
		s = s[:maxMessage]
	}
	return s
}

// Translate turns an error of the cluster into the error of the API. Field errors of a validation
// go to details.fields, so a form can show them next to the field. An error that is not one of
// the known cases stays as it is and reaches the caller as an internal error.
func Translate(err error) error {
	if err == nil {
		return nil
	}
	var status apierrors.APIStatus
	var away net.Error
	switch {
	case errors.Is(err, ErrNotServed):
		return ops.Unavailable("%s", Safe(err.Error()))
	case errors.As(err, &away):
		return ops.Unavailable("the cluster cannot be reached")
	case !errors.As(err, &status):
		return err
	}
	switch {
	case apierrors.IsNotFound(err):
		return ops.NotFound("the object was not found")
	case apierrors.IsInvalid(err):
		var fields []ops.FieldError
		if d := status.Status().Details; d != nil {
			for _, c := range d.Causes {
				fields = append(fields, ops.FieldError{Path: strings.TrimPrefix(c.Field, "."), Message: Safe(c.Message)})
			}
		}
		if len(fields) == 0 {
			return ops.Invalid("%s", Safe(status.Status().Message))
		}
		return ops.InvalidFields("the cluster refused the object", fields)
	case apierrors.IsBadRequest(err):
		return ops.Invalid("%s", Safe(status.Status().Message))
	case apierrors.IsForbidden(err):
		return ops.Forbidden("the console has no right to do this in the cluster")
	case apierrors.IsTimeout(err), apierrors.IsServerTimeout(err), apierrors.IsServiceUnavailable(err), apierrors.IsTooManyRequests(err):
		return ops.Unavailable("the cluster did not answer in time")
	}
	return err
}
