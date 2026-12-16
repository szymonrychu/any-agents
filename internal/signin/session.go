package signin

import (
	"errors"
	"net/http"

	"github.com/szymonrychu/any-agents/internal/actorcred"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// identifyCookie finds the actor of a web login. A write that carries the
// cookie must pass the cross-origin check first, before anything is renewed.
func (a *Auth) identifyCookie(r *http.Request, handle string, renew bool) (identity, error) {
	if renew && !safeMethod(r.Method) {
		if err := a.cop.Check(r); err != nil {
			return identity{}, ops.Forbidden("cross-origin requests that change something are refused")
		}
	}
	s, err := a.use(r, handle, renew)
	if err != nil {
		return identity{}, err
	}
	p := s.Principal
	return identity{expires: s.ExpiresAt, actor: ops.Actor{Subject: p.Subject, Name: p.Name, Kind: ops.ActorPerson, Via: ops.ViaWeb,
		Client: p.Client, Roles: p.Roles, Credential: actorcred.New(s.IDToken)}}, nil
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// use reads the session of a request and, when the request is the use of a
// person and the identity is due, renews it. A renewal that cannot reach the
// issuer never ends the session: the identity is used until its expiry plus
// skew, and then the answer is 503.
func (a *Auth) use(r *http.Request, handle string, renew bool) (Session, error) {
	ctx := r.Context()
	s, err := a.sessions.Peek(ctx, handle)
	if err != nil {
		return Session{}, a.sessionError(r, err)
	}
	if !renew || !s.due(a.now()) {
		return s, nil
	}
	next, err := a.sessions.Refresh(ctx, handle)
	switch {
	case err == nil:
		return next, nil
	case errors.Is(err, ErrEnded):
		return Session{}, a.sessionError(r, err)
	}
	// The issuer could not be asked. Never log the error text: it may quote a request.
	a.log.WarnContext(ctx, "renewing a login failed, keeping it", "unreachable", errors.Is(err, ErrUnreachable))
	if s.ExpiresAt.IsZero() || a.now().Before(s.ExpiresAt.Add(skew)) {
		return s, nil
	}
	return Session{}, unavailable("the sign-in is kept; the identity provider cannot be reached, try again shortly")
}

func (a *Auth) sessionError(r *http.Request, err error) error {
	if errors.Is(err, ErrEnded) {
		return ops.Unauthenticated("the login is over, sign in again")
	}
	a.log.ErrorContext(r.Context(), "reading the session failed", "path", r.URL.Path)
	return unavailable("the sign-in cannot be read")
}
