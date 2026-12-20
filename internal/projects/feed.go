package projects

import (
	"context"
	"sort"
	"strings"
)

type FeedRepositories struct {
	GitHub []string `json:"github"`
	GitLab []string `json:"gitlab"`
}

type FeedProject struct {
	Title        string           `json:"title"`
	Agents       []string         `json:"agents"`
	Repositories FeedRepositories `json:"repositories"`
	Source       string           `json:"source"`
}

type FeedGlobalAgent struct {
	Grants map[string]string `json:"grants"`
}

type FeedGlobal struct {
	Agents map[string]FeedGlobalAgent `json:"agents"`
}

type Feed struct {
	Projects map[string]FeedProject `json:"projects"`
	Global   FeedGlobal             `json:"global"`
}

func (s *Service) Feed(ctx context.Context) (Feed, error) {
	view := map[string]entry{}
	for id, title := range s.o.Titles {
		view[id] = entry{title: title, repos: s.o.Repositories[id], managed: "helm"}
	}
	var rows []Row
	if s.o.Store != nil {
		var err error
		if rows, err = s.o.Store.Fresh(ctx); err != nil {
			return Feed{}, err
		}
		for _, r := range rows {
			if _, declared := view[r.ID]; !declared {
				view[r.ID] = entry{title: r.Title, repos: r.Repositories, managed: "console"}
			}
		}
	}
	agents := map[string][]string{}
	short := func(agent string) string { return agent[strings.LastIndex(agent, "/")+1:] }
	for agent, project := range s.o.Agents {
		agents[project] = append(agents[project], short(agent))
	}
	for agent, project := range s.place(rows, true) {
		agents[project] = append(agents[project], short(agent))
	}
	out := Feed{Projects: make(map[string]FeedProject, len(view)), Global: FeedGlobal{Agents: map[string]FeedGlobalAgent{}}}
	for id, e := range view {
		list := agents[id]
		sort.Strings(list)
		out.Projects[id] = FeedProject{Title: e.title, Agents: nonNil(list), Source: e.managed,
			Repositories: FeedRepositories{GitHub: nonNil(e.repos.GitHub), GitLab: nonNil(e.repos.GitLab)}}
	}
	for agent, g := range s.o.Global {
		grants := map[string]string{}
		for k, v := range g.Grants {
			grants[k] = v
		}
		out.Global.Agents[agent] = FeedGlobalAgent{Grants: grants}
	}
	return out, nil
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}
