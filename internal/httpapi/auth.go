package httpapi

import (
	"errors"
	"net/http"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// Authenticator turns a request into the actor behind it. A failure is answered
// with a JSON 401, never a redirect; return an *ops.Error to say more.
type Authenticator interface {
	Authenticate(r *http.Request) (ops.Actor, error)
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
			if !errors.As(err, &oe) || oe.Code != ops.CodeUnauthenticated {
				oe = ops.Unauthenticated("authentication required")
			}
			writeError(w, oe)
			return
		}
		h.ServeHTTP(w, r.WithContext(ops.WithActor(r.Context(), actor)))
	})
}
