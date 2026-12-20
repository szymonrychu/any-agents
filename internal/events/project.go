package events

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/szymonrychu/any-agents/internal/store"
)

func (l *Log) belongs(ctx context.Context, e store.Event, project string) (bool, error) {
	if project == "" {
		return true, nil
	}
	var d struct {
		ProjectID string `json:"project_id"`
		RunID     string `json:"run_id"`
		SessionID string `json:"session_id"`
		Kind      string `json:"kind"`
		Spec      struct {
			Agent string `json:"agent"`
			Rules []struct {
				Agent string `json:"agent"`
			} `json:"rules"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return false, nil
	}
	if e.Type == "health.updated" || (d.Kind == "kagent_unavailable" || d.Kind == "alerts_blocked") && e.Type == "attention.created" {
		return true, nil
	}
	if d.ProjectID != "" {
		return d.ProjectID == project, nil
	}
	if e.Subject.Kind == "schedule" || e.Subject.Kind == "webhook" {
		agents := []string{d.Spec.Agent}
		for _, r := range d.Spec.Rules {
			agents = append(agents, r.Agent)
		}
		return l.o.ProjectOf != nil && slices.ContainsFunc(agents, func(a string) bool {
			return a != "" && l.o.ProjectOf(l.o.AgentNamespace+"/"+a) == project
		}), nil
	}
	run, _ := strconv.ParseInt(d.RunID, 10, 64)
	var found bool
	err := l.o.Pool.QueryRow(ctx, `SELECT coalesce(coalesce((SELECT project_id FROM runs WHERE id = $1), (SELECT project_id FROM sessions WHERE id = $2)) = $3, false)`,
		run, d.SessionID, project).Scan(&found)
	return found, err
}
