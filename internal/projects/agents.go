package projects

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

func (s *Service) assignAgents(ctx context.Context, tx pgx.Tx, project string, in []string) ([]contract.AgentPin, error) {
	want := slices.Clone(in)
	slices.Sort(want)
	want = slices.Compact(want)
	for _, agent := range want {
		if !s.Unpinned(agent) {
			return nil, ops.Invalid("%s cannot be assigned: only an agent that the configuration lists in no project, and that is not global, can", agent)
		}
	}
	current, err := assignments(ctx, tx)
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, agent := range want {
		if current[agent] != project {
			changed = append(changed, agent)
		}
	}
	for agent, p := range current {
		if p == project && !slices.Contains(want, agent) {
			changed = append(changed, agent)
		}
	}
	slices.Sort(changed)
	proposed := map[string]string{}
	for _, agent := range changed {
		proposed[agent] = config.DefaultProject
		if slices.Contains(want, agent) {
			proposed[agent] = project
		}
		if err := s.refuseWhileAgentInUse(ctx, tx, agent); err != nil {
			return nil, err
		}
	}
	if err := s.refuseSplitPairs(ctx, proposed); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM project_agents WHERE project_id = $1", project); err != nil {
		return nil, err
	}
	pins := make([]contract.AgentPin, 0, len(want))
	for _, agent := range want {
		if _, err := tx.Exec(ctx, "INSERT INTO project_agents (agent, project_id) VALUES ($1, $2) ON CONFLICT (agent) DO UPDATE SET project_id = $2", agent, project); err != nil {
			return nil, err
		}
		pins = append(pins, contract.AgentPin{Name: agent})
	}
	return pins, nil
}

func assignments(ctx context.Context, tx pgx.Tx) (map[string]string, error) {
	rows, err := tx.Query(ctx, "SELECT agent, project_id FROM project_agents")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var agent, project string
		if err := rows.Scan(&agent, &project); err != nil {
			return nil, err
		}
		out[agent] = project
	}
	return out, rows.Err()
}

func (s *Service) refuseWhileAgentInUse(ctx context.Context, tx pgx.Tx, agent string) error {
	if err := store.Lock(ctx, tx, AgentLock(agent)); err != nil {
		return err
	}
	var active int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM runs WHERE agent = $1 AND state NOT IN ('succeeded', 'failed', 'cancelled')", agent).Scan(&active); err != nil {
		return err
	}
	if active > 0 {
		return ops.PreconditionFailed("%s has %d runs that are not finished; wait for them or cancel them", agent, active)
	}
	if s.agentInUse == nil {
		return ops.Unavailable("the cluster objects that name the agent cannot be read")
	}
	names, err := s.agentInUse(ctx, agent)
	if err != nil {
		return ops.Unavailable("the cluster objects that name the agent cannot be read")
	}
	if len(names) > 0 {
		return ops.PreconditionFailed("%s is named by %s; remove or change them first", agent, strings.Join(names, ", "))
	}
	return nil
}

func (s *Service) refuseSplitPairs(ctx context.Context, proposed map[string]string) error {
	now := s.placement(ctx)
	project := func(agent string) string {
		if p, ok := proposed[agent]; ok {
			return p
		}
		if p, ok := s.o.Agents[agent]; ok {
			return p
		}
		if p, ok := now[agent]; ok {
			return p
		}
		return config.DefaultProject
	}
	for name, pairs := range map[string]map[string][]string{"agent_starts": s.o.Starts, "agent_reads": s.o.Reads} {
		for from, targets := range pairs {
			for _, to := range targets {
				_, moving := proposed[from]
				if _, toMoves := proposed[to]; to == "*" || (!moving && !toMoves) || s.isGlobal(from) || s.isGlobal(to) {
					continue
				}
				if project(from) != project(to) {
					return ops.PreconditionFailed("%s: %s names %s, and the assignment would put them in different projects", name, from, to)
				}
			}
		}
	}
	return nil
}

func AgentLock(agent string) string { return "agentproject:" + agent }
