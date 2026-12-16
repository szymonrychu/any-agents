package sessions

import (
	"context"
	"encoding/json"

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
	return nil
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
