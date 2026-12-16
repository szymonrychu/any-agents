package signin

import (
	"errors"
	"strings"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// Claims are the claims of a verified token.
type Claims map[string]any

// ErrNoAccess means the token is genuine but its person is in no group that
// gives a role.
var ErrNoAccess = errors.New("signin: no group gives a role")

// Principal is what the service makes of the claims of a verified token.
type Principal struct {
	Subject string
	Name    string
	// Client is the authorized party (azp) of the token.
	Client string
	Roles  []ops.Role
}

func (c Claims) str(name string) string {
	s, _ := c[name].(string)
	return s
}

// strings reads a claim that is one string or a list of them.
func (c Claims) strings(name string) []string {
	switch v := c[name].(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// serviceAccount reports whether the token is one of a Keycloak service account.
func (c Claims) serviceAccount() bool {
	_, hasClientID := c["clientId"]
	return hasClientID || strings.HasPrefix(c.str("preferred_username"), "service-account-")
}

// MapClaims turns the claims of a verified token into a principal; it is the
// function the session manager calls on every login and refresh. It returns
// ErrNoAccess when the person is in none of the role groups.
func (a *Auth) MapClaims(c Claims) (Principal, error) {
	have := map[string]bool{}
	for _, g := range c.strings(a.set.groupsClaim()) {
		have[strings.TrimPrefix(g, "/")] = true
	}
	var roles []ops.Role
	for _, rg := range []struct {
		role   ops.Role
		groups []string
	}{{ops.RoleViewer, a.set.ViewerGroups}, {ops.RoleOperator, a.set.OperatorGroups}, {ops.RoleAdmin, a.set.AdminGroups}} {
		for _, g := range rg.groups {
			if have[strings.TrimPrefix(g, "/")] {
				roles = append(roles, rg.role)
				break
			}
		}
	}
	if len(roles) == 0 {
		return Principal{}, ErrNoAccess
	}
	name := c.str("name")
	if name == "" {
		name = c.str("preferred_username")
	}
	return Principal{Subject: c.str("sub"), Name: name, Client: c.str("azp"), Roles: roles}, nil
}
