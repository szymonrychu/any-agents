package config

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// Forge is the operation that the tool proxy asks before it forwards the opening or the merge of a pull
// request. Without ServiceAccounts it is off.
type Forge struct {
	Listen string `koanf:"listen"`
	// ServiceAccounts, as namespace/name, may call the operation; its tokens have the audience brand.Name-forge.
	ServiceAccounts []string      `koanf:"service_accounts"`
	Tools           []string      `koanf:"tools"`
	Expire          time.Duration `koanf:"expire"`
}

func (c *Config) validateForge() error {
	f := c.Forge
	if len(f.ServiceAccounts) == 0 {
		return nil
	}
	for _, sa := range f.ServiceAccounts {
		if ns, name, ok := strings.Cut(sa, "/"); !ok || ns == "" || name == "" || strings.Contains(name, "/") {
			return fmt.Errorf("forge.service_accounts: %q must be namespace/name", sa)
		}
	}
	_, port, err := net.SplitHostPort(f.Listen)
	if err != nil {
		return fmt.Errorf("forge.listen %q: %w", f.Listen, err)
	}
	if port != "0" {
		for _, other := range []string{c.Listen, c.AgentsListen, c.Metrics.Listen, c.Webhook.Listen} {
			if f.Listen == other {
				return fmt.Errorf("forge.listen %q is taken: the operation gets a listener of its own", f.Listen)
			}
		}
	}
	if c.Gate.URL == "" {
		return errors.New("forge.service_accounts needs gate.url: the gate holds the credentials of the forges")
	}
	if f.Expire <= 0 {
		return errors.New("forge.expire must be positive")
	}
	return nil
}
