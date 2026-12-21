package config

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	DefaultProject = "default"
	GlobalProject  = "global"
)

var projectID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,38}[a-z0-9]$`)

type ProjectRepositories struct {
	GitHub []string `json:"github,omitempty"`
	GitLab []string `json:"gitlab,omitempty"`
}

type Project struct {
	Title        string              `json:"title"`
	Repositories ProjectRepositories `json:"repositories,omitempty"`
}

func ValidProjectID(id string) bool {
	return projectID.MatchString(id) && id != GlobalProject && id != "all"
}

func RepositoryListed(entries []string, path string) bool {
	return slices.ContainsFunc(entries, func(e string) bool {
		owner, star := strings.CutSuffix(e, "/*")
		if star {
			return len(path) > len(owner) && strings.EqualFold(path[:len(owner)+1], owner+"/")
		}
		return strings.EqualFold(e, path)
	})
}

func (c *Config) ProjectMap() (map[string]Project, error) {
	out := map[string]Project{}
	if strings.TrimSpace(c.Projects) != "" {
		if err := json.Unmarshal([]byte(c.Projects), &out); err != nil {
			return nil, fmt.Errorf("projects is not a JSON map of project id to {title, repositories}: %w", err)
		}
	}
	for id := range out {
		if !ValidProjectID(id) {
			return nil, fmt.Errorf("projects: %q is not a valid project id (%s, and not global or all)", id, projectID)
		}
	}
	if _, ok := out[DefaultProject]; !ok {
		out[DefaultProject] = Project{Title: DefaultProject}
	}
	return out, nil
}

func (c *Config) Reserved() ([]string, error) {
	declared, err := c.ProjectMap()
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for id := range declared {
		set[id] = true
	}
	for _, id := range c.ProjectsReserved {
		if !ValidProjectID(id) {
			return nil, fmt.Errorf("projects_reserved: %q is not a valid project id", id)
		}
		set[id] = true
	}
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

type GlobalAgent struct {
	Grants map[string]string `json:"grants,omitempty"`
	Matrix string            `json:"matrix,omitempty"`
	// CrossRead lets a session bound to global read every project; it then starts and sends nothing.
	CrossRead bool `json:"cross_read,omitempty"`
}

type globalSetting struct {
	Agents map[string]GlobalAgent `json:"agents"`
}

func (c *Config) GlobalMap() (map[string]GlobalAgent, error) {
	var in globalSetting
	if strings.TrimSpace(c.Global) != "" {
		if err := json.Unmarshal([]byte(c.Global), &in); err != nil {
			return nil, fmt.Errorf("global is not a JSON object {agents: {agent: {grants, matrix, cross_read}}}: %w", err)
		}
	}
	if in.Agents == nil {
		in.Agents = map[string]GlobalAgent{}
	}
	return in.Agents, nil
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
	if _, err := c.Reserved(); err != nil {
		return err
	}
	agents, err := c.AgentMap()
	if err != nil {
		return err
	}
	global, err := c.GlobalMap()
	if err != nil {
		return err
	}
	if err := validateGlobal(global, agents, projects); err != nil {
		return err
	}
	for agent, e := range agents {
		if _, isGlobal := global[agent]; isGlobal {
			continue
		}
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
				_, fromGlobal := global[agent]
				_, toGlobal := global[target]
				if target != "*" && !fromGlobal && !toGlobal && c.projectOfAgent(agents, target) != c.projectOfAgent(agents, agent) {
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

func validateGlobal(global map[string]GlobalAgent, agents map[string]AgentEntry, projects map[string]Project) error {
	for agent, g := range global {
		e, ok := agents[agent]
		if !ok {
			return fmt.Errorf("global.agents: %q is not one of agents", agent)
		}
		if e.Project != "" {
			return fmt.Errorf("global.agents: %q is global and cannot also name the project %q", agent, e.Project)
		}
		for project, role := range g.Grants {
			if _, declared := projects[project]; !declared && project != "*" {
				return fmt.Errorf("global.agents: %q holds a grant on %q, which projects does not declare", agent, project)
			}
			if role != "read" && role != "write" {
				return fmt.Errorf("global.agents: %q holds %q on %q; a grant is read or write", agent, role, project)
			}
		}
		if _, declared := projects[g.Matrix]; g.Matrix != "" && !declared {
			return fmt.Errorf("global.agents: %q binds Matrix sessions to %q, which projects does not declare", agent, g.Matrix)
		}
	}
	return nil
}
