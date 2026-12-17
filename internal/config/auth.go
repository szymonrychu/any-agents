package config

import (
	"errors"
	"fmt"

	"github.com/szymonrychu/any-agents/internal/gatelink"
	"github.com/szymonrychu/any-agents/internal/signin"
)

const (
	ModeLoopback = "loopback"
	ModeOIDC     = "oidc"

	sessionKeyMin = 32
	kagentOwn     = "kagent-agent-info"
)

func (c *Config) OIDC() bool { return c.Auth.Mode == ModeOIDC }

func (c *Config) SignIn() signin.Settings {
	a := c.Auth
	return signin.Settings{Issuer: a.Issuer, ClientID: a.ClientID, PublicURL: c.PublicURL, Audiences: a.Audiences, Clients: a.Clients,
		ServiceAccounts: a.ServiceAccounts, GroupsClaim: a.GroupsClaim, ViewerGroups: a.ViewerGroups, OperatorGroups: a.OperatorGroups,
		AdminGroups: a.AdminGroups, AgentAudience: a.AgentAudience, TrustedOrigins: a.TrustedOrigins}
}

func (c *Config) validateAuth() error {
	switch c.Auth.Mode {
	case ModeLoopback:
		if c.Auth.Issuer != "" || c.Auth.ClientID != "" {
			return errors.New("auth: an issuer or a client is set but auth.mode is loopback: set it to oidc")
		}
		return nil
	case ModeOIDC:
	default:
		return fmt.Errorf("auth.mode %q is not loopback or oidc", c.Auth.Mode)
	}
	if err := c.SignIn().Validate(); err != nil {
		return err
	}
	if c.SignIn().Audience() == kagentOwn {
		return fmt.Errorf("auth.agent_audience must not be %s: the tokens agents send to kagent would be good here", kagentOwn)
	}
	if c.SignIn().Audience() == gatelink.Audience {
		return fmt.Errorf("auth.agent_audience must not be %s: the tokens agents push with would be good here", gatelink.Audience)
	}
	if len(c.Auth.SessionKey) < sessionKeyMin {
		return fmt.Errorf("auth.session_key must have %d characters or more", sessionKeyMin)
	}
	return nil
}
