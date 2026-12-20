package config

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const DefaultProject = "default"

var projectID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,38}[a-z0-9]$`)

type ProjectRepositories struct {
	GitHub []string `json:"github,omitempty"`
	GitLab []string `json:"gitlab,omitempty"`
}

type Project struct {
	Title        string              `json:"title"`
	Repositories ProjectRepositories `json:"repositories,omitempty"`
}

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
	for name, raw := range map[string]string{"agent_reads": c.AgentReads, "agent_starts": c.AgentStarts} {
		wired, err := agentMap(name, raw)
		if err != nil {
			return err
		}
		for agent, targets := range wired {
			for _, target := range targets {
				if target != "*" && c.projectOfAgent(agents, target) != c.projectOfAgent(agents, agent) {
					return fmt.Errorf("%s: %q names %q, which belongs to another project", name, agent, target)
				}
			}
		}
	}
	return nil
}

func (c *Config) projectOfAgent(agents map[string]AgentEntry, agent string) string {
	if e, ok := agents[agent]; ok {
		return c.AgentProject(e)
	}
	return DefaultProject
}
