package signin

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/szymonrychu/any-agents/internal/actorcred"
	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/oidcsession"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// mapIdentity is the Map of the session manager: the claims of a verified ID token become the stored
// identity, at login and at every refresh. A person with no role group is refused.
func (a *Auth) mapIdentity(claims map[string]any, _ string) (json.RawMessage, error) {
	p, err := a.MapClaims(Claims(claims))
	if err != nil {
		return nil, err
	}
	return json.Marshal(p)
}

// identifyCookie finds the actor of a web login. A write that carries the
// cookie must pass the cross-origin check first, before anything is renewed.
// A request that is use renews the login when it is due; an open stream only reads it.
func (a *Auth) identifyCookie(r *http.Request, renew bool) (identity, error) {
	m := a.mgr.Load()
	if m == nil {
		if _, err := r.Cookie(brand.Name + "_session"); err != nil {
			return identity{}, oidcsession.ErrNoSession
		}
		_, err := a.manager()
		return identity{}, err
	}
	if renew && !safeMethod(r.Method) {
		if err := a.cop.Check(r); err != nil {
			return identity{}, ops.Forbidden("cross-origin requests that change something are refused")
		}
	}
	read := m.Peek
	if renew {
		read = m.Current
	}
	s, err := read(r)
	switch {
	case err == nil:
	case errors.Is(err, oidcsession.ErrNoSession):
		return identity{}, err
	case errors.Is(err, oidcsession.ErrEnded), errors.Is(err, oidcsession.ErrNotRenewed):
		return identity{}, ops.Unauthenticated("the login is over, sign in again")
	case errors.Is(err, oidcsession.ErrUnavailable):
		return identity{}, unavailable("the sign-in is kept; the identity provider cannot be reached, try again shortly")
	default:
		a.log.ErrorContext(r.Context(), "reading the session failed", "path", r.URL.Path)
		return identity{}, unavailable("the sign-in cannot be read")
	}
	var p Principal
	if json.Unmarshal(s.Identity, &p) != nil || p.Subject == "" {
		return identity{}, ops.Unauthenticated("the login is over, sign in again")
	}
	// the ID token comes from Current only; it may be past its end by the skew
	cred, access := actorcred.New(s.IDToken()), actorcred.New(s.AccessToken())
	if !a.now().Before(s.ExpiresAt) {
		cred, access = cred.Stale(), access.Stale()
	}
	return identity{expires: s.ExpiresAt, actor: ops.Actor{Subject: p.Subject, Name: p.Name, Kind: ops.ActorPerson, Via: ops.ViaWeb,
		Client: p.Client, Roles: p.Roles, Credential: cred, Access: access}}, nil
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}
