package config

import (
	"fmt"
	"net"
	"net/url"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/gatelink"
)

type Gate struct {
	// URL is where the server reads the content of changes: the internal listener of the gate process.
	URL string `koanf:"url"`
	Key Secret `koanf:"key"`

	Listen         string `koanf:"listen"`
	InternalListen string `koanf:"internal_listen"`
	Dir            string `koanf:"dir"`
	CA             string `koanf:"ca"`

	LFSObjectBytes int64 `koanf:"lfs_object_bytes"`
	LFSPushBytes   int64 `koanf:"lfs_push_bytes"`
	LFSRepoBytes   int64 `koanf:"lfs_repo_bytes"`
}

func (c *Config) validateGate() error {
	g := c.Gate
	if g.Key != "" && len(g.Key) < gatelink.MinKey {
		return fmt.Errorf("gate.key must have %d characters or more", gatelink.MinKey)
	}
	if g.URL != "" {
		if u, err := url.Parse(g.URL); err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" {
			return fmt.Errorf("gate.url %q is not an http address", g.URL)
		}
	}
	for name, n := range map[string]int64{"gate.lfs_object_bytes": g.LFSObjectBytes, "gate.lfs_push_bytes": g.LFSPushBytes, "gate.lfs_repo_bytes": g.LFSRepoBytes} {
		if n < 0 {
			return fmt.Errorf("%s must not be negative", name)
		}
	}
	for name, addr := range map[string]string{"gate.listen": g.Listen, "gate.internal_listen": g.InternalListen} {
		if _, _, err := net.SplitHostPort(addr); err != nil {
			return fmt.Errorf("%s %q: %w", name, addr, err)
		}
	}
	return nil
}

func (c *Config) RequireGate() error {
	var missing []string
	if c.Database.URL == "" {
		missing = append(missing, "the database (set "+brand.EnvPrefix+"DATABASE_URL or "+brand.EnvPrefix+"DATABASE_FILE)")
	}
	if c.Kagent.URL == "" {
		missing = append(missing, "the kagent address (set "+brand.EnvPrefix+"KAGENT_URL)")
	}
	if c.Gate.Key == "" {
		missing = append(missing, "the key of the calls from the server (set "+brand.EnvPrefix+"GATE_KEY)")
	}
	if c.Gate.Dir == "" {
		missing = append(missing, "the data directory (set "+brand.EnvPrefix+"GATE_DIR)")
	}
	return notConfigured(missing)
}
