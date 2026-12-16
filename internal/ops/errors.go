package ops

import (
	"errors"
	"fmt"
	"net/http"
)

// Code is the machine-readable class of an error.
type Code string

// The error codes of the contract.
const (
	CodeInvalid            Code = "invalid"
	CodeUnauthenticated    Code = "unauthenticated"
	CodeForbidden          Code = "forbidden"
	CodeNotFound           Code = "not_found"
	CodeConflict           Code = "conflict"
	CodeManagedByCode      Code = "managed_by_code"
	CodePreconditionFailed Code = "precondition_failed"
	CodeLimitReached       Code = "limit_reached"
	CodeUnavailable        Code = "unavailable"
	CodeInternal           Code = "internal"
)

// Error is the one error of the API; HTTP and MCP return the same object.
type Error struct {
	Code      Code           `json:"code" jsonschema:"invalid, unauthenticated, forbidden, not_found, conflict, managed_by_code, precondition_failed, limit_reached, unavailable or internal"`
	Message   string         `json:"message" jsonschema:"what went wrong, safe to show to a person"`
	Details   map[string]any `json:"details,omitempty" jsonschema:"code-specific data: details.current for a conflict, details.fields for field errors"`
	Retryable bool           `json:"retryable" jsonschema:"the same call may succeed later"`
}

// Error implements error.
func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// HTTPStatus is the status the HTTP transport answers with.
func (e *Error) HTTPStatus() int {
	switch e.Code {
	case CodeInvalid:
		return http.StatusBadRequest
	case CodeUnauthenticated:
		return http.StatusUnauthorized
	case CodeForbidden:
		return http.StatusForbidden
	case CodeNotFound:
		return http.StatusNotFound
	case CodeConflict, CodeManagedByCode:
		return http.StatusConflict
	case CodePreconditionFailed:
		return http.StatusPreconditionFailed
	case CodeLimitReached:
		return http.StatusTooManyRequests
	case CodeUnavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// ErrorBody is the JSON body of every error response and the MCP tool error.
type ErrorBody struct {
	Error *Error `json:"error"`
}

// Envelope wraps e in the wire shape {"error": {...}}.
func Envelope(e *Error) ErrorBody { return ErrorBody{Error: e} }

func newError(code Code, retryable bool, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), Retryable: retryable}
}

// Invalid is a request the caller must change.
func Invalid(format string, args ...any) *Error { return newError(CodeInvalid, false, format, args...) }

// InvalidFields is Invalid with per-field errors in details.fields.
func InvalidFields(message string, fields []FieldError) *Error {
	e := newError(CodeInvalid, false, "%s", message)
	e.Details = map[string]any{"fields": fields}
	return e
}

// FieldError names one invalid field.
type FieldError struct {
	Path    string `json:"path" jsonschema:"dotted path of the field"`
	Message string `json:"message" jsonschema:"what is wrong with it"`
}

// Unauthenticated means no or an invalid credential.
func Unauthenticated(format string, args ...any) *Error {
	return newError(CodeUnauthenticated, false, format, args...)
}

// Forbidden means the actor may not do this.
func Forbidden(format string, args ...any) *Error {
	return newError(CodeForbidden, false, format, args...)
}

// NotFound means the object does not exist.
func NotFound(format string, args ...any) *Error {
	return newError(CodeNotFound, false, format, args...)
}

// Conflict is a stale version; current is the object as it is now.
func Conflict(message string, current any) *Error {
	e := newError(CodeConflict, false, "%s", message)
	if current != nil {
		e.Details = map[string]any{"current": current}
	}
	return e
}

// ManagedByCode means the object is owned by git or helm and not writable here.
func ManagedByCode(format string, args ...any) *Error {
	return newError(CodeManagedByCode, false, format, args...)
}

// PreconditionFailed means a stated precondition (expected_head) no longer holds.
func PreconditionFailed(format string, args ...any) *Error {
	return newError(CodePreconditionFailed, false, format, args...)
}

// LimitReached means a quota or limit stops the call; it may pass later.
func LimitReached(format string, args ...any) *Error {
	return newError(CodeLimitReached, true, format, args...)
}

// Unavailable means a dependency is down or the feature is not built; retry later.
func Unavailable(format string, args ...any) *Error {
	return newError(CodeUnavailable, true, format, args...)
}

// Internal is a bug or an unexpected failure; the message stays generic.
func Internal() *Error { return newError(CodeInternal, false, "internal error") }

// FromError returns err as an *Error. Anything that is not an *Error is
// reported as a generic internal error, so SQL text, hostnames and secrets in a
// wrapped cause never reach a client; the second result is the cause to log.
func FromError(err error) (*Error, error) {
	var oe *Error
	if errors.As(err, &oe) {
		return oe, nil
	}
	return Internal(), err
}
