package signin

import (
	"context"
	"errors"
	"time"

	"github.com/szymonrychu/any-agents/internal/httpapi"
)

// Errors of a SessionManager. ErrUnreachable and ErrNoAccess are shared with the
// token checks.
var (
	// ErrEnded means the login is over: the issuer ended it, the person logged
	// out, or an identity could not be proven again. It is the error streams use.
	ErrEnded = httpapi.ErrEnded
	// ErrLoginRefused means the issuer did not accept the code of a login attempt.
	ErrLoginRefused = errors.New("signin: the issuer refused the login")
)

// Session is a login as the manager keeps it: the identity read from the last
// verified ID token, and the token itself.
type Session struct {
	Principal Principal
	// IDToken is the verified ID token of the login. The Matrix connector gets it
	// as the proof of who asks; it is never stored by the console outside the manager.
	IDToken string
	// IssuedAt is when the identity was read; ExpiresAt is when it stops being
	// usable (from expires_in), zero when there is no known end.
	IssuedAt  time.Time
	ExpiresAt time.Time
}

// due reports whether a request should renew the identity: less than
// min(30s, a quarter of its lifetime) is left. There is no renewal without a
// request, and none without an end.
func (s Session) due(now time.Time) bool {
	if s.ExpiresAt.IsZero() {
		return false
	}
	lead := min(30*time.Second, s.ExpiresAt.Sub(s.IssuedAt)/4)
	return s.ExpiresAt.Sub(now) < lead
}

// OpenInput is what a login attempt gives the manager after the callback.
type OpenInput struct {
	Code         string
	CodeVerifier string
	Nonce        string
	RedirectURI  string
}

// SessionManager keeps the web logins by the session contract S-24 (rules 1 to
// 11): the session lives in the database behind a random handle, the manager
// alone talks to the issuer's token endpoint, and a refresh re-reads the
// identity with VerifyID and MapClaims, one refresh at a time across replicas.
//
// The reviewed package internal/oidcsession of any-skills is to implement it.
// Until then the only implementation is signintest.Sessions, which is a test
// double. What the service still lacks for a real login is that manager, a
// Store over the Postgres of the service for it, and its migration.
type SessionManager interface {
	// Open exchanges the code, verifies the ID token (nonce included), maps the
	// claims and starts a session. It returns the handle for the cookie.
	// Errors: ErrLoginRefused, ErrNoAccess, ErrUnreachable.
	Open(ctx context.Context, in OpenInput) (handle string, s Session, err error)
	// Peek reads the session without renewing it. ErrEnded when it is over.
	Peek(ctx context.Context, handle string) (Session, error)
	// Refresh renews the session now and re-reads the identity. ErrEnded when
	// the issuer ended it or the identity cannot be proven or mapped any more;
	// ErrUnreachable (or any other error) when it could not be asked, in which
	// case the session is not ended.
	Refresh(ctx context.Context, handle string) (Session, error)
	// End logs out: takes the refresh lease, revokes the refresh token, deletes
	// the session and returns the end_session URL with id_token_hint (client_id
	// only when the session had ended already). The URL is returned even for an
	// unknown handle.
	End(ctx context.Context, handle string) (logoutURL string, err error)
}
