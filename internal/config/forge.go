package config

import (
	"errors"
	"fmt"
	"net"
	"slices"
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
	var others []string
	if len(c.ProjectsFeed.ServiceAccounts) > 0 {
		others = append(others, c.ProjectsFeed.Listen)
	}
	if err := c.ownOperation("forge", f.Listen, f.ServiceAccounts, others...); err != nil {
		return err
	}
	if c.Gate.URL == "" {
		return errors.New("forge.service_accounts needs gate.url: the gate holds the credentials of the forges")
	}
	if f.Expire <= 0 {
		return errors.New("forge.expire must be positive")
	}
	return nil
}

// ownOperation checks the callers (namespace/name) of an operation and that its listener is its own.
func (c *Config) ownOperation(name, listen string, accounts []string, others ...string) error {
	for _, sa := range accounts {
		if ns, n, ok := strings.Cut(sa, "/"); !ok || ns == "" || n == "" || strings.Contains(n, "/") {
			return fmt.Errorf("%s.service_accounts: %q must be namespace/name", name, sa)
		}
	}
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("%s.listen %q: %w", name, listen, err)
	}
	if port != "0" && slices.Contains(append([]string{c.Listen, c.AgentsListen, c.Metrics.Listen, c.Webhook.Listen}, others...), listen) {
		return fmt.Errorf("%s.listen %q is taken: the operation gets a listener of its own", name, listen)
	}
	return nil
}
