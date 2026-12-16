package signin_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

const publicURL = "https://console.example.com"

// env is a sign-in setup against the fake provider.
type env struct {
	P    *signintest.Provider
	Auth *signin.Auth
	Logs *bytes.Buffer
}

func settings(p *signintest.Provider) signin.Settings {
	return signin.Settings{
		Issuer: p.Issuer, ClientID: signintest.ClientID, PublicURL: publicURL,
		Audiences: []string{"console"}, Clients: []string{"claude"},
		ViewerGroups: []string{"viewers"}, OperatorGroups: []string{"ops"}, AdminGroups: []string{"admins"},
	}
}

func newEnv(t *testing.T, mod func(*signin.Settings, *signin.Options)) *env {
	t.Helper()
	p := signintest.NewProvider(t)
	p.AddUser("u-viewer", "Vera", "viewers")
	p.AddUser("u-ops", "Olga", "ops")
	p.AddUser("u-admin", "Adam", "admins", "ops")
	p.AddUser("u-none", "Nobody", "strangers")
	logs := &bytes.Buffer{}
	o := signin.Options{Settings: settings(p), Logger: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	if mod != nil {
		mod(&o.Settings, &o)
	}
	a, err := signin.New(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	return &env{P: p, Auth: a, Logs: logs}
}

func (e *env) bearer(sub string) string { return e.P.Sign(e.P.Claims(sub, "console", "claude")) }

func request(method, path, token string) *http.Request {
	r := httptest.NewRequest(method, "https://console.example.com"+path, nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

func errCode(err error) ops.Code {
	e, _ := ops.FromError(err)
	return e.Code
}

func read(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func has(s string, subs ...string) bool {
	for _, x := range subs {
		if !strings.Contains(s, x) {
			return false
		}
	}
	return true
}

func slogTo(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug}))
}
