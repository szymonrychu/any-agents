package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

func jsonOrNil(a *contract.Activity) any {
	if a == nil {
		return nil
	}
	b, _ := json.Marshal(a)
	return string(b)
}

// SyncKagent reads the sessions kagent has. One that the console did not start is stored as a root
// with an unknown origin; a name changed in kagent is taken over; one kagent no longer has is marked
// deleted (its transcript stays).
func (s *Service) SyncKagent(ctx context.Context) error {
	seen := map[string]kagent.Session{}
	token := ""
	for {
		page, err := s.o.Kagent.ListSessions(ctx, kagent.ListSessionsOptions{PageToken: token, Limit: 100})
		if err != nil {
			return err
		}
		for _, ks := range page.Sessions {
			seen[ks.ID] = ks
		}
		if token = page.NextToken; token == "" {
			break
		}
	}
	known, err := store.Many[struct {
		ID   string `db:"id"`
		Name string `db:"name"`
		St   string `db:"state"`
	}](ctx, s.o.Pool, "SELECT id, name, state FROM sessions")
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, k := range known {
		have[k.ID] = true
		ks, ok := seen[k.ID]
		switch {
		case !ok && k.St != string(contract.SessionDeleted):
			if err := s.markDeleted(ctx, k.ID); err != nil {
				return err
			}
		case ok && ks.Name != "" && s.o.Mask(ks.Name) != k.Name:
			if err := store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, "UPDATE sessions SET name = $2, updated_at = now() WHERE id = $1", k.ID, s.o.Mask(ks.Name))
				return err
			}); err != nil {
				return err
			}
		}
	}
	for id, ks := range seen {
		if !have[id] {
			if err := s.adopt(ctx, ks); err != nil {
				return err
			}
		}
	}
	return s.followChats(ctx, seen)
}

// followChats takes over the time of the newest turn of the sessions that go on elsewhere. kagent's
// own update time of a session is for its runtime, so the turns of each agent are asked for, only
// those that changed since the last look.
func (s *Service) followChats(ctx context.Context, seen map[string]kagent.Session) error {
	if s.since == nil {
		s.since = map[kagent.AgentRef]time.Time{}
	}
	agents := map[kagent.AgentRef]bool{}
	for _, ks := range seen {
		agents[ks.Agent] = true
	}
	var errs []error
	for agent := range agents {
		after := s.since[agent]
		if !after.IsZero() {
			after = after.Add(-time.Second)
		}
		changed, err := s.o.Kagent.ChangedSessions(ctx, agent, after)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		newest := s.since[agent]
		for id, at := range changed {
			if err := s.moveActivity(ctx, id, at); err != nil {
				return err
			}
			if at.After(newest) {
				newest = at
			}
		}
		s.since[agent] = newest
	}
	return errors.Join(errs...)
}

func (s *Service) moveActivity(ctx context.Context, id string, at time.Time) error {
	return store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE sessions SET last_activity_at = $2, updated_at = now() WHERE id = $1 AND origin = 'unknown' AND last_activity_at < $2
			AND NOT EXISTS (SELECT 1 FROM runs WHERE session_id = $1 AND state IN `+activeRun+`)`, id, at)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		r, err := getRow(ctx, tx, id)
		if err != nil {
			return err
		}
		return s.emit(ctx, tx, "session.updated", r, watcherActor)
	})
}

func (s *Service) markDeleted(ctx context.Context, id string) error {
	return store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE sessions SET state = 'deleted', current_activity = NULL, updated_at = now() WHERE id = $1", id); err != nil {
			return err
		}
		r, err := getRow(ctx, tx, id)
		if err != nil {
			return err
		}
		return s.emit(ctx, tx, "session.updated", r, watcherActor)
	})
}

func (s *Service) adopt(ctx context.Context, ks kagent.Session) error {
	creator := contract.Actor{Subject: ks.Creator, Name: "unknown origin", Kind: ops.ActorSystem}
	return store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin)
			VALUES ($1, $2, $3, 'idle', $1, $4, $5, $6, 'unknown') ON CONFLICT (id) DO NOTHING`,
			ks.ID, s.o.Mask(ks.Name), ks.Agent.String(), creatorJSON(creator), ks.CreatedAt, ks.UpdatedAt)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		r, err := getRow(ctx, tx, ks.ID)
		if err != nil {
			return err
		}
		return s.emit(ctx, tx, "session.created", r, watcherActor)
	})
}
