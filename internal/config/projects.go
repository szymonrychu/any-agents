package config

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// DefaultProject is the project of an agent that names none; it is always declared.
const DefaultProject = "default"

var projectID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,38}[a-z0-9]$`)

// ProjectRepositories lists the repositories of a project by forge.
type ProjectRepositories struct {
	GitHub []string `json:"github,omitempty"`
	GitLab []string `json:"gitlab,omitempty"`
}

// Project is one space: a title and its repositories.
type Project struct {
	Title        string              `json:"title"`
	Repositories ProjectRepositories `json:"repositories,omitempty"`
}

// ProjectMap parses the projects setting: project id to its title and repositories. The default project is always present.
func (c *Config) ProjectMap() (map[string]Project, error) {
	out := map[string]Project{}
	if strings.TrimSpace(c.Projects) != "" {
		if err := json.Unmarshal([]byte(c.Projects), &out); err != nil {
			return nil, fmt.Errorf("projects is not a JSON map of project id to {title, repositories}: %w", err)
		}
	}
	for id := range out {
		if !projectID.MatchString(id) || id == "global" || id == "all" {
			return nil, fmt.Errorf("projects: %q is not a valid project id (%s, and not global or all)", id, projectID)
		}
	}
	if _, ok := out[DefaultProject]; !ok {
		out[DefaultProject] = Project{Title: DefaultProject}
	}
	return out, nil
}

// AgentProject is the project of an agent entry: its own, or the default one.
func (c *Config) AgentProject(e AgentEntry) string {
	if e.Project == "" {
		return DefaultProject
	}
	return e.Project
}

func (c *Config) validateProjects() error {
	projects, err := c.ProjectMap()
	if err != nil {
		return err
	}
	agents, err := c.AgentMap()
	if err != nil {
		return err
	}
	for agent, e := range agents {
		if _, ok := projects[c.AgentProject(e)]; !ok {
			return fmt.Errorf("agents: %q names the project %q, which projects does not declare", agent, c.AgentProject(e))
		}
	}
	return nil
}
