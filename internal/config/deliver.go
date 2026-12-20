package config

// Deliver is the operation through which the messages service sends into sessions. Without ServiceAccounts it is off.
type Deliver struct {
	Listen string `koanf:"listen"`
	// ServiceAccounts, as namespace/name, may call the operation; its tokens have the audience brand.Name-deliver.
	ServiceAccounts []string `koanf:"service_accounts"`
}

func (c *Config) validateDeliver() error {
	if len(c.Deliver.ServiceAccounts) == 0 {
		return nil
	}
	var others []string
	if len(c.Forge.ServiceAccounts) > 0 {
		others = append(others, c.Forge.Listen)
	}
	if len(c.ProjectsFeed.ServiceAccounts) > 0 {
		others = append(others, c.ProjectsFeed.Listen)
	}
	return c.ownOperation("deliver", c.Deliver.Listen, c.Deliver.ServiceAccounts, others...)
}
