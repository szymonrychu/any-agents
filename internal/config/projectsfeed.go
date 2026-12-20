package config

type ProjectsFeed struct {
	Listen          string   `koanf:"listen"`
	ServiceAccounts []string `koanf:"service_accounts"`
}

func (c *Config) validateProjectsFeed() error {
	if len(c.ProjectsFeed.ServiceAccounts) == 0 {
		return nil
	}
	var others []string
	if len(c.Forge.ServiceAccounts) > 0 {
		others = append(others, c.Forge.Listen)
	}
	if len(c.Deliver.ServiceAccounts) > 0 {
		others = append(others, c.Deliver.Listen)
	}
	return c.ownOperation("projects_feed", c.ProjectsFeed.Listen, c.ProjectsFeed.ServiceAccounts, others...)
}
