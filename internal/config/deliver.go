package config

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Deliver is the operation through which the messages service sends into sessions and the spec service wakes agents.
// Without ServiceAccounts and WakeServiceAccounts it is off.
type Deliver struct {
	Listen string `koanf:"listen"`
	// ServiceAccounts, as namespace/name, may call the send operation; its tokens have the audience brand.Name-deliver.
	ServiceAccounts []string `koanf:"service_accounts"`
	// WakeServiceAccounts, as namespace/name, may call POST /wake and nothing else.
	WakeServiceAccounts []string `koanf:"wake_service_accounts"`
	// WakeAgents, as namespace/name, are the agents that a wake may reach.
	WakeAgents []string `koanf:"wake_agents"`
	// RecentWithin is how long after its last activity a session still takes a wake.
	RecentWithin time.Duration `koanf:"recent_within"`
	// WakeSpawnsPerHour caps the sessions that wakes of one group may spawn in an hour.
	WakeSpawnsPerHour int `koanf:"wake_spawns_per_hour"`
	// WakesPerGroupPerHour and WakesPerTenantPerHour cap every wake, sends and joins included, so that agents cannot wake each other in a loop.
	WakesPerGroupPerHour  int `koanf:"wakes_per_group_per_hour"`
	WakesPerTenantPerHour int `koanf:"wakes_per_tenant_per_hour"`
}

func (c *Config) validateDeliver() error {
	d := c.Deliver
	if len(d.ServiceAccounts) == 0 && len(d.WakeServiceAccounts) == 0 {
		return nil
	}
	for _, a := range d.WakeAgents {
		if ns, n, ok := strings.Cut(a, "/"); !ok || ns == "" || n == "" || strings.Contains(n, "/") {
			return fmt.Errorf("deliver.wake_agents: %q must be namespace/name", a)
		}
	}
	if len(d.WakeServiceAccounts) > 0 && len(d.WakeAgents) == 0 {
		return errors.New("deliver.wake_service_accounts needs deliver.wake_agents")
	}
	if d.RecentWithin <= 0 {
		return errors.New("deliver.recent_within must be positive")
	}
	if d.WakeSpawnsPerHour < 1 {
		return errors.New("deliver.wake_spawns_per_hour must be at least 1")
	}
	if d.WakesPerGroupPerHour < 1 || d.WakesPerTenantPerHour < 1 {
		return errors.New("deliver.wakes_per_group_per_hour and deliver.wakes_per_tenant_per_hour must be at least 1")
	}
	var others []string
	if len(c.Forge.ServiceAccounts) > 0 {
		others = append(others, c.Forge.Listen)
	}
	if len(c.ProjectsFeed.ServiceAccounts) > 0 {
		others = append(others, c.ProjectsFeed.Listen)
	}
	return c.ownOperation("deliver", d.Listen, append(append([]string{}, d.ServiceAccounts...), d.WakeServiceAccounts...), others...)
}
