package signin

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
)

const (
	callbackPath = "/auth/callback"
	// maxNext bounds the page a login returns to.
	maxNext = 2048
)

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

func (a *Auth) mountWeb(m *httpapi.Mux) {
	m.Handle(http.MethodGet, "/auth/login", http.HandlerFunc(a.login))
	m.Handle(http.MethodGet, callbackPath, http.HandlerFunc(a.callback))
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

func (a *Auth) login(w http.ResponseWriter, r *http.Request) {
	m, err := a.manager()
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	m.Start(w, r, localPath(r.URL.Query().Get("next")))
}

func (a *Auth) callback(w http.ResponseWriter, r *http.Request) {
	m, err := a.manager()
	if err != nil {
		writeErr(w, err)
		return
	}
	l, err := m.Callback(w, r)
	if err != nil {
		a.log.InfoContext(r.Context(), "login refused", "reason", err.Error())
		writeErr(w, ops.Unauthenticated("the login was refused or took too long, start again"))
		return
	}
	a.log.InfoContext(r.Context(), "login", "subject", l.Session.Subject)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, localPath(l.Next), http.StatusSeeOther)
}

// logout ends the session, then sends the browser to the issuer's own logout: without that step the next
// page would sign straight back in. The issuer is another origin, and a browser that applies form-action
// 'self' to the redirect of a form POST would block it, so the answer is a page of this site that moves on.
func (a *Auth) logout(w http.ResponseWriter, r *http.Request) {
	if err := a.cop.Check(r); err != nil {
		writeErr(w, ops.Forbidden("cross-origin requests that change something are refused"))
		return
	}
	m, err := a.manager()
	if err != nil {
		writeErr(w, err)
		return
	}
	to, err := m.Logout(w, r)
	if err != nil {
		writeErr(w, unavailable("the logout could not be finished, try again"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = signedOut.Execute(w, to)
}

var signedOut = template.Must(template.New("signedout").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta http-equiv="refresh" content="0;url={{.}}"><title>Signing out</title></head>
<body><p>Signing out. <a href="{{.}}">Continue</a> if nothing happens.</p></body></html>
`))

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
