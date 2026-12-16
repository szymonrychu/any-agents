package signin

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/szymonrychu/any-agents/internal/brand"
)

// Settings are the sign-in settings of the service. There is no setting for how
// long a login lasts: the identity provider alone decides that.
type Settings struct {
	// Issuer is the URL of the OIDC provider (Keycloak realm). https, or a loopback host for development.
	Issuer string `koanf:"issuer"`
	// ClientID is the OIDC client of the web login; its ID tokens carry it as audience.
	ClientID string `koanf:"client_id"`
	// PublicURL is the origin browsers and MCP clients reach the service at, e.g. https://console.example.com.
	PublicURL string `koanf:"public_url"`
	// Audiences are the audiences of bearer tokens accepted for the API and MCP.
	Audiences []string `koanf:"audiences"`
	// Clients are the authorized parties (azp) of bearer tokens accepted; a token passes with either.
	Clients []string `koanf:"clients"`
	// ServiceAccounts lists the clients whose service account tokens are accepted. Others are refused.
	ServiceAccounts []string `koanf:"service_accounts"`
	// GroupsClaim is the token claim that lists the groups (groups when empty).
	GroupsClaim string `koanf:"groups_claim"`
	// ViewerGroups, OperatorGroups and AdminGroups give the roles; a person has the highest of them.
	ViewerGroups   []string `koanf:"viewer_groups"`
	OperatorGroups []string `koanf:"operator_groups"`
	AdminGroups    []string `koanf:"admin_groups"`
	// AgentAudience is the audience an actor token must carry for this service (DefaultAgentAudience when empty). Pass
	// Audience() to kagent.Client.AgentResolver: a token for another MCP server could be replayed here otherwise.
	AgentAudience string `koanf:"agent_audience"`
	// TrustedOrigins are further origins allowed to send cookie-authenticated writes; PublicURL always is.
	TrustedOrigins []string `koanf:"trusted_origins"`
}

// DefaultAgentAudience is the audience of actor tokens meant for this service.
const DefaultAgentAudience = brand.Name

// Audience returns the audience of actor tokens for this service.
func (s Settings) Audience() string {
	if s.AgentAudience == "" {
		return DefaultAgentAudience
	}
	return s.AgentAudience
}

func (s Settings) groupsClaim() string {
	if s.GroupsClaim == "" {
		return "groups"
	}
	return s.GroupsClaim
}

// Validate reports the first problem with the settings.
func (s Settings) Validate() error {
	if err := checkURL("issuer", s.Issuer, true); err != nil {
		return err
	}
	if err := checkURL("public_url", s.PublicURL, true); err != nil {
		return err
	}
	if s.ClientID == "" {
		return errors.New("signin: client_id is empty")
	}
	if len(s.Audiences)+len(s.Clients) == 0 {
		return errors.New("signin: audiences and clients are both empty, so no bearer token could be accepted")
	}
	if len(s.ViewerGroups)+len(s.OperatorGroups)+len(s.AdminGroups) == 0 {
		return errors.New("signin: no group is mapped to a role, so nobody could do anything")
	}
	for _, o := range s.TrustedOrigins {
		if err := checkURL("trusted_origins", o, false); err != nil {
			return err
		}
	}
	return nil
}

// checkURL wants an absolute https URL; http is for loopback hosts only.
func checkURL(name, raw string, allowPath bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("signin: %s %q is not an absolute URL", name, raw)
	}
	if !allowPath && u.Path != "" {
		return fmt.Errorf("signin: %s %q must be an origin without a path", name, raw)
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback(u.Hostname())) {
		return fmt.Errorf("signin: %s %q must be https", name, raw)
	}
	return nil
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
