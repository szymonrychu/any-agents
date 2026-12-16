package signin

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
)

const (
	sessionCookie = "__Host-session"
	loginCookie   = "__Host-login-"
	// loginWindow is how long one login attempt may take (S-24 rule 1: not a lifetime of a login).
	loginWindow = 10 * time.Minute
	// cookieAge is the browser maximum; the age of the cookie means nothing (S-24 rule 5).
	cookieAge = 400 * 24 * time.Hour
	// maxNext bounds the page a login returns to.
	maxNext = 2048
)

var stateForm = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// attempt is what a login attempt keeps in its cookie until the callback.
type attempt struct {
	Verifier string `json:"v"`
	Nonce    string `json:"n"`
	Next     string `json:"x"`
	Started  int64  `json:"t"`
}

func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// localPath returns next when it is a page of this service, else "/": a login
// must never send a person to another site.
func localPath(next string) string {
	if next == "" || len(next) > maxNext || next[0] != '/' || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t\x00") {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.Host != "" || u.Scheme != "" {
		return "/"
	}
	return next
}

func (a *Auth) redirectURI() string { return a.set.PublicURL + "/auth/callback" }

func (a *Auth) mountWeb(m *httpapi.Mux) {
	m.Handle(http.MethodGet, "/auth/login", http.HandlerFunc(a.login))
	m.Handle(http.MethodGet, "/auth/callback", http.HandlerFunc(a.callback))
	m.Handle(http.MethodPost, "/auth/logout", http.HandlerFunc(a.logout))
	m.Handle(http.MethodGet, "/auth/session", http.HandlerFunc(a.session))
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	e, _ := ops.FromError(err)
	var he httpapi.HeaderError
	if errors.As(err, &he) {
		for k, v := range he.Headers() {
			w.Header()[k] = v
		}
	}
	write(w, e.HTTPStatus(), ops.Envelope(e))
}

func (a *Auth) setCookie(w http.ResponseWriter, name, value string, maxAge time.Duration) {
	c := &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: int(maxAge.Seconds())}
	if maxAge < 0 {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

// login starts an attempt: authorization code with PKCE, state and nonce.
func (a *Auth) login(w http.ResponseWriter, r *http.Request) {
	meta, err := a.v.discover(r.Context())
	if err != nil {
		writeErr(w, unavailable("the identity provider cannot be reached"))
		return
	}
	state, nonce, verifier := random(), random(), random()
	sum := sha256.Sum256([]byte(verifier))
	val, _ := json.Marshal(attempt{Verifier: verifier, Nonce: nonce, Next: localPath(r.URL.Query().Get("next")), Started: a.now().Unix()})
	a.setCookie(w, loginCookie+state, base64.RawURLEncoding.EncodeToString(val), loginWindow)

	u, err := url.Parse(meta.AuthURL)
	if err != nil {
		writeErr(w, ops.Internal())
		return
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", a.set.ClientID)
	q.Set("redirect_uri", a.redirectURI())
	q.Set("scope", "openid offline_access")
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, u.String(), http.StatusFound)
}

// callback finishes an attempt. The attempt is found by its state, so several
// tabs may log in at once, and it is used up on the first call.
func (a *Auth) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	if !stateForm.MatchString(state) {
		writeErr(w, ops.Invalid("the login attempt is unknown"))
		return
	}
	c, err := r.Cookie(loginCookie + state)
	if err != nil {
		writeErr(w, ops.Invalid("the login attempt is unknown or was used already"))
		return
	}
	a.setCookie(w, loginCookie+state, "", -1)
	var at attempt
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil || json.Unmarshal(raw, &at) != nil || a.now().Sub(time.Unix(at.Started, 0)) > loginWindow || at.Verifier == "" || at.Nonce == "" {
		writeErr(w, ops.Invalid("the login attempt took too long or is damaged, start again"))
		return
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		writeErr(w, ops.Unauthenticated("the identity provider did not let you in"))
		return
	}
	handle, s, err := a.sessions.Open(r.Context(), OpenInput{Code: q.Get("code"), CodeVerifier: at.Verifier, Nonce: at.Nonce, RedirectURI: a.redirectURI()})
	switch {
	case errors.Is(err, ErrNoAccess):
		writeErr(w, ops.Forbidden("your account is in none of the groups that give access"))
		return
	case errors.Is(err, ErrUnreachable):
		writeErr(w, unavailable("the identity provider cannot be reached"))
		return
	case err != nil:
		a.log.InfoContext(r.Context(), "login refused", "unreachable", false)
		writeErr(w, ops.Unauthenticated("the login was refused"))
		return
	}
	a.log.InfoContext(r.Context(), "login", "subject", s.Principal.Subject)
	a.setCookie(w, sessionCookie, handle, cookieAge)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, localPath(at.Next), http.StatusSeeOther)
}

// logout ends the session and returns where the issuer's own logout is; without
// that step the next page would sign straight back in.
func (a *Auth) logout(w http.ResponseWriter, r *http.Request) {
	if err := a.cop.Check(r); err != nil {
		writeErr(w, ops.Forbidden("cross-origin requests that change something are refused"))
		return
	}
	handle := ""
	if c, err := r.Cookie(sessionCookie); err == nil {
		handle = c.Value
	}
	u, err := a.sessions.End(r.Context(), handle)
	if err != nil {
		writeErr(w, unavailable("the logout could not be finished, try again"))
		return
	}
	a.setCookie(w, sessionCookie, "", -1)
	write(w, http.StatusOK, map[string]string{"logout_url": u})
}

// session renews the login when it is due and answers its absolute expiry. A
// visible page calls it; an open stream never does.
func (a *Auth) session(w http.ResponseWriter, r *http.Request) {
	id, err := a.identify(r, true)
	if err != nil {
		writeErr(w, err)
		return
	}
	if id.actor.Via != ops.ViaWeb {
		writeErr(w, ops.Unauthenticated("there is no web login on this request"))
		return
	}
	out := map[string]any{"subject": id.actor.Subject, "expires_in": 0, "renewable": true}
	if !id.expires.IsZero() {
		out["expires_at"] = id.expires.UTC().Format(time.RFC3339)
		out["expires_in"] = max(0, int(id.expires.Sub(a.now()).Seconds()+0.999))
	}
	write(w, http.StatusOK, out)
}
