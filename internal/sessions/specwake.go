package sessions

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
)

const spawnPrompt = "The previous session about spec %s is gone and this session owns it now: read it (spec_get, task_list, decision_list, comment_list), call subscribe, and carry the work on.\n\n"

// SpecWake wakes an agent about a spec. Every wake is queued under the group of its subscription, so that the queue
// serialises the group: it joins the group's unfinished run, else continues the given session or the newest session of
// the group while they are usable, else spawns a run of the agent, at most WakeSpawnsPerHour times an hour.
func (s *Service) SpecWake(ctx context.Context, in contract.SpecWakeIn) (contract.SpecWakeOut, error) {
	spec, err := s.wakeScope(in)
	if err != nil {
		return contract.SpecWakeOut{}, err
	}
	now, err := s.o.Clock.Now(ctx, s.o.Pool)
	if err != nil {
		return contract.SpecWakeOut{}, err
	}
	enqueue := func(continueSession, prefix string) (queue.EnqueueResult, error) {
		source := string(contract.SourceWebhook)
		if continueSession != "" {
			source = string(contract.SourceSession)
		}
		return s.o.Queue.Enqueue(ctx, store.ActorFrom(ctx), queue.EnqueueInput{IdempotencyKey: "wake:" + in.IdempotencyKey,
			Title: "Wake about spec " + spec, Agent: in.Agent, Source: source, SourceRef: "sdd:" + spec, GroupKey: in.Group,
			Prompt: prefix + in.Text, ProjectID: in.Tenant, ContinueSessionID: continueSession})
	}
	out := func(d contract.WakeDisposition, res queue.EnqueueResult, session string) (contract.SpecWakeOut, error) {
		return contract.SpecWakeOut{Disposition: d, RunID: itoa(res.Run.ID), SessionID: session}, nil
	}

	var group, tenant int
	if err := s.o.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE r.group_key = $1), count(*) FROM run_events e JOIN runs r ON r.id = e.run_id
		WHERE r.group_key LIKE $2 AND e.at > $3`, in.Group, "sdd:"+in.Tenant+"/%", now.Add(-time.Hour)).Scan(&group, &tenant); err != nil {
		return contract.SpecWakeOut{}, err
	}
	if group >= s.o.WakesPerGroupPerHour || tenant >= s.o.WakesPerTenantPerHour {
		return contract.SpecWakeOut{}, ops.LimitReached("wakes are capped at %d per group and %d per tenant an hour", s.o.WakesPerGroupPerHour, s.o.WakesPerTenantPerHour)
	}

	var unfinished int
	if err := s.o.Pool.QueryRow(ctx, "SELECT count(*) FROM runs WHERE group_key = $1 AND agent = $2 AND state IN "+unfinishedRun, in.Group, in.Agent).Scan(&unfinished); err != nil {
		return contract.SpecWakeOut{}, err
	}
	if unfinished > 0 {
		res, err := enqueue("", "")
		if err != nil {
			return contract.SpecWakeOut{}, err
		}
		return out(contract.WakeJoined, res, "")
	}

	candidates := []string{in.Session}
	var newest string
	err = s.o.Pool.QueryRow(ctx, "SELECT session_id FROM runs WHERE group_key = $1 AND agent = $2 AND session_id <> '' ORDER BY id DESC LIMIT 1", in.Group, in.Agent).Scan(&newest)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return contract.SpecWakeOut{}, err
	}
	candidates = append(candidates, newest)
	for i, id := range candidates {
		if id == "" || (i == 1 && id == in.Session) {
			continue
		}
		ok, err := s.wakeUsable(ctx, in, id, i == 0, now)
		if err != nil {
			return contract.SpecWakeOut{}, err
		}
		if !ok {
			continue
		}
		res, err := enqueue(id, "")
		if err != nil {
			return contract.SpecWakeOut{}, err
		}
		return out(contract.WakeSent, res, id)
	}

	var spawned int
	if err := s.o.Pool.QueryRow(ctx, "SELECT count(*) FROM runs WHERE group_key = $1 AND agent = $2 AND continue_session_id = '' AND created_at > $3",
		in.Group, in.Agent, now.Add(-time.Hour)).Scan(&spawned); err != nil {
		return contract.SpecWakeOut{}, err
	}
	if spawned >= s.o.WakeSpawnsPerHour {
		return contract.SpecWakeOut{}, ops.LimitReached("the wakes of this group spawned %d sessions within an hour", spawned)
	}
	res, err := enqueue("", strings.Replace(spawnPrompt, "%s", spec, 1))
	if err != nil {
		return contract.SpecWakeOut{}, err
	}
	return out(contract.WakeSpawned, res, "")
}

// wakeScope checks who a wake may reach and returns the spec of its group, sdd:<tenant>/<spec>/<agent>.
func (s *Service) wakeScope(in contract.SpecWakeIn) (string, error) {
	spec, ok := strings.CutPrefix(in.Group, "sdd:"+in.Tenant+"/")
	spec, rest, found := strings.Cut(spec, "/")
	if !ok || !found || spec == "" || rest != in.Agent || strings.TrimSpace(in.Text) == "" {
		return "", ops.Invalid("group must be sdd:<tenant>/<spec>/<agent>, and text is required")
	}
	if !slices.Contains(s.o.WakeAgents, in.Agent) {
		return "", ops.Invalid("%s may not be woken", in.Agent)
	}
	if s.o.ProjectOf(in.Agent) == config.GlobalProject {
		if s.o.CanWrite == nil || !s.o.CanWrite(in.Agent, in.Tenant) {
			return "", ops.Forbidden("%s holds no write grant on the project %s", in.Agent, in.Tenant)
		}
	} else if s.o.ProjectOf(in.Agent) != in.Tenant {
		return "", ops.Forbidden("%s belongs to another project", in.Agent)
	}
	return spec, nil
}

// wakeUsable reports whether the session takes the wake: it exists, is not deleted, crashed, failed or archived, and
// has an unfinished run or was active within RecentWithin. A given session of another agent or project is refused.
func (s *Service) wakeUsable(ctx context.Context, in contract.SpecWakeIn, id string, given bool, now time.Time) (bool, error) {
	r, err := getRow(ctx, s.o.Pool, id)
	if err != nil {
		var e *ops.Error
		if errors.As(err, &e) && e.Code == ops.CodeNotFound {
			return false, nil
		}
		return false, err
	}
	project := r.ProjectID
	if project == "" {
		project = s.o.ProjectOf(r.Agent)
	}
	if r.Agent != in.Agent || project != in.Tenant {
		if given {
			return false, ops.Forbidden("the session belongs to another agent or project")
		}
		return false, nil
	}
	switch contract.SessionState(r.State) {
	case contract.SessionDeleted, contract.SessionCrashed, contract.SessionFailed:
		return false, nil
	}
	if r.Archived {
		return false, nil
	}
	var unfinished int
	if err := s.o.Pool.QueryRow(ctx, "SELECT count(*) FROM runs WHERE (session_id = $1 OR continue_session_id = $1) AND state IN "+unfinishedRun, id).Scan(&unfinished); err != nil {
		return false, err
	}
	return unfinished > 0 || now.Sub(r.LastActivityAt) <= s.o.RecentWithin, nil
}
