package httpapi

import (
	"errors"
	"net/http"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// Authenticator turns a request into the actor behind it. A failure is answered
// with a JSON 401, never a redirect. Return an *ops.Error to say more: an
// unauthenticated, forbidden or unavailable one keeps its status, anything else
// is a plain 401. An error that has Headers() (see HeaderError) sets them on the
// answer, for the OAuth challenge and Retry-After.
type Authenticator interface {
	Authenticate(r *http.Request) (ops.Actor, error)
}

// HeaderError is an authentication error that adds headers to its answer.
type HeaderError interface {
	error
	Headers() http.Header
}

// Authenticated wraps h: the actor is put in the request context, or the
// request is refused. With no Authenticator nobody is let in.
func Authenticated(a Authenticator, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a == nil {
			writeError(w, ops.Unauthenticated("no authenticator is configured"))
			return
		}
		actor, err := a.Authenticate(r)
		if err != nil {
			var oe *ops.Error
			if !errors.As(err, &oe) || !keepsStatus(oe.Code) {
				oe = ops.Unauthenticated("authentication required")
			}
			var he HeaderError
			if errors.As(err, &he) {
				for k, v := range he.Headers() {
					w.Header()[k] = v
				}
			}
			writeError(w, oe)
			return
		}
		h.ServeHTTP(w, r.WithContext(ops.WithActor(r.Context(), actor)))
	})
}

func keepsStatus(c ops.Code) bool {
	return c == ops.CodeUnauthenticated || c == ops.CodeForbidden || c == ops.CodeUnavailable
}
