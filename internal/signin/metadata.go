package signin

import (
	"encoding/json"
	"net/http"

	"github.com/szymonrychu/any-agents/internal/httpapi"
)

// Mount serves the routes of sign-in on the mux: the protected resource
// metadata of the MCP endpoint (RFC 9728), and, when there is a session
// manager, /auth/login, /auth/callback, POST /auth/logout and GET /auth/session.
// Each route is transport-only: add them to the transport list of the parity test.
func (a *Auth) Mount(m *httpapi.Mux) {
	m.Handle(http.MethodGet, "/.well-known/oauth-protected-resource"+mcpPath, http.HandlerFunc(a.protectedResource))
	if a.sessions != nil {
		a.mountWeb(m)
	}
}

// protectedResource tells an MCP client where to sign in. It advertises
// offline_access so the client gets a refresh token and keeps the session
// itself: the service is only a resource server for MCP.
func (a *Auth) protectedResource(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"resource":                 a.set.PublicURL + mcpPath,
		"authorization_servers":    []string{a.set.Issuer},
		"scopes_supported":         []string{"openid", "offline_access"},
		"bearer_methods_supported": []string{"header"},
	})
}
