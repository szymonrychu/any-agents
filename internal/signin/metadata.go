package signin

import (
	"encoding/json"
	"net/http"

	"github.com/szymonrychu/any-agents/internal/httpapi"
)

// Mount serves the routes of sign-in on the mux: the protected resource
// metadata of the MCP endpoint (RFC 9728), and, when there is a Store
// manager, /auth/login, /auth/callback, POST /auth/logout and GET /auth/session.
// Each route is transport-only: add them to the transport list of the parity test.
func (a *Auth) Mount(m *httpapi.Mux) {
	m.Handle(http.MethodGet, MetadataPath(mcpPath), http.HandlerFunc(a.protectedResource))
	if a.web {
		a.mountWeb(m)
	}
}

// protectedResource tells an MCP client where to sign in. Keycloak issues an
// online refresh token without offline_access, so it is never advertised: an
// offline token would survive a Keycloak logout. The service is only a
// resource server for MCP.
func (a *Auth) protectedResource(w http.ResponseWriter, r *http.Request) {
	ProtectedResource(a.set.PublicURL, a.set.Issuer, mcpPath)(w, r)
}

// ProtectedResource serves the RFC 9728 document of the MCP resource at path.
func ProtectedResource(publicURL, issuer, path string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resource":                 publicURL + path,
			"authorization_servers":    []string{issuer},
			"scopes_supported":         []string{"openid"},
			"bearer_methods_supported": []string{"header"},
		})
	}
}

// MetadataPath is where the document of the MCP resource at path is served.
func MetadataPath(path string) string { return "/.well-known/oauth-protected-resource" + path }

// Challenge is the WWW-Authenticate value that sends a client to the document of the MCP resource at path.
func Challenge(publicURL, path string) string {
	return `Bearer resource_metadata="` + publicURL + MetadataPath(path) + `", scope="openid"`
}
