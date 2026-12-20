package projects

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
)

func (s *Service) ProjectDelete(ctx context.Context, in contract.ProjectDeleteIn) (contract.Ack, error) {
	err := s.write(ctx, func(tx pgx.Tx) error {
		title, err := lockRowTitle(ctx, tx, in.ID)
		switch {
		case errors.Is(err, errNoRow) && s.declared(in.ID):
			return ops.ManagedByCode("the project %s is declared in code and cannot be deleted here", in.ID)
		case errors.Is(err, errNoRow):
			return ops.NotFound("there is no console project %s", in.ID)
		case err != nil:
			return err
		}
		if s.declared(in.ID) {
			if _, err := tx.Exec(ctx, "DELETE FROM project_agents WHERE project_id = $1", in.ID); err != nil {
				return err
			}
		} else if err := s.refuseWhileInUse(ctx, tx, in.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM projects WHERE id = $1", in.ID); err != nil {
			return err
		}
		return appendEvent(ctx, tx, "project.deleted", infoOf(in.ID, title, config.ProjectRepositories{}))
	})
	return contract.Ack{OK: err == nil}, err
}

func (s *Service) refuseWhileInUse(ctx context.Context, tx pgx.Tx, id string) error {
	var active int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM runs WHERE project_id = $1 AND state NOT IN ('succeeded', 'failed', 'cancelled')", id).Scan(&active); err != nil {
		return err
	}
	if active > 0 {
		return ops.PreconditionFailed("the project %s has %d runs that are not finished; wait for them or cancel them", id, active)
	}
	var assigned int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM project_agents WHERE project_id = $1", id).Scan(&assigned); err != nil {
		return err
	}
	if assigned > 0 {
		if assigned == 1 {
			return ops.PreconditionFailed("1 agent is assigned to the project %s; unassign it first", id)
		}
		return ops.PreconditionFailed("%d agents are assigned to the project %s; unassign them first", assigned, id)
	}
	if s.inUse == nil {
		return ops.Unavailable("the cluster objects that name the project cannot be read")
	}
	names, err := s.inUse(ctx, id)
	if err != nil {
		return ops.Unavailable("the cluster objects that name the project cannot be read")
	}
	if len(names) > 0 {
		return ops.PreconditionFailed("the project %s is named by %s; remove or change them first", id, strings.Join(names, ", "))
	}
	return nil
}
