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
	s.agents = map[kagent.AgentRef]bool{}
	for _, ks := range seen {
		s.agents[ks.Agent] = true
	}
	return s.followChats(ctx, true)
}

// followChats takes over the state and the time of the newest turn of the sessions that go on
// elsewhere. kagent's own update time of a session is for its runtime, so the turns of each agent
// are asked for, only those that changed since the last look. A session the console does not know
// yet is adopted. A full look (wide) goes back over a window, so that a final status that landed
// behind a newer one is not missed.
func (s *Service) followChats(ctx context.Context, wide bool) error {
	if s.since == nil {
		s.since = map[kagent.AgentRef]time.Time{}
	}
	var errs []error
	for agent := range s.agents {
		after := s.since[agent]
		if !after.IsZero() {
			after = after.Add(-time.Second)
			if wide {
				after = s.since[agent].Add(-lookBack)
			}
		}
		changed, err := s.o.Kagent.ChangedSessions(ctx, agent, after)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		prev := s.since[agent]
		newest := prev
		var failed time.Time
		for id, ch := range changed {
			if err := s.adoptKnown(ctx, id); err != nil {
				if errors.Is(err, kagent.ErrSessionGone) {
					continue
				}
				if ctx.Err() != nil || errors.Is(err, store.ErrFenced) {
					return err
				}
				errs = append(errs, err)
				if failed.IsZero() || ch.At.Before(failed) {
					failed = ch.At
				}
				continue
			}
			if err := s.moveActivity(ctx, id, ch); err != nil {
				return err
			}
			if ch.At.After(newest) {
				newest = ch.At
			}
		}
		if !failed.IsZero() && failed.Before(newest) {
			newest = failed
			if newest.Before(prev) {
				newest = prev
			}
		}
		s.since[agent] = newest
	}
	return errors.Join(errs...)
}

// lookBack is how far a full look goes back.
const lookBack = 2 * time.Minute

// adoptKnown adopts the session of the id when the console has no row of it yet.
func (s *Service) adoptKnown(ctx context.Context, id string) error {
	var have bool
	if err := s.o.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM sessions WHERE id = $1)", id).Scan(&have); err != nil || have {
		return err
	}
	ks, err := s.o.Kagent.GetSession(ctx, id)
	if err != nil {
		return err
	}
	return s.adopt(ctx, ks)
}

// sessionStateOfTurn is the state of a session whose newest turn is in the state; false for a state the
// client does not know.
func sessionStateOfTurn(st kagent.State) (contract.SessionState, bool) {
	switch st {
	case kagent.StateSubmitted, kagent.StateWorking:
		return contract.SessionWorking, true
	case kagent.StateInputRequired, kagent.StateAuthRequired:
		return contract.SessionWaitingInput, true
	case kagent.StateCompleted, kagent.StateCanceled:
		return contract.SessionIdle, true
	case kagent.StateFailed, kagent.StateRejected:
		return contract.SessionFailed, true
	}
	return "", false
}

func (s *Service) moveActivity(ctx context.Context, id string, ch kagent.Change) error {
	state, known := sessionStateOfTurn(ch.State)
	return store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		var seen time.Time
		if err := tx.QueryRow(ctx, "SELECT last_activity_at FROM sessions WHERE id = $1 FOR UPDATE", id).Scan(&seen); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE sessions SET state = CASE WHEN $3 THEN $4 ELSE state END, cause = CASE WHEN $3 THEN '' ELSE cause END, last_activity_at = greatest(last_activity_at, $2), updated_at = now()
			WHERE id = $1 AND origin = 'unknown' AND state <> 'deleted' AND (last_activity_at < $2 OR ($3 AND state <> $4 AND (last_activity_at = created_at OR last_activity_at = $2)))
			AND NOT EXISTS (SELECT 1 FROM runs WHERE session_id = $1 AND state IN `+activeRun+`)`, id, ch.At, known, string(state))
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		r, err := getRow(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.emit(ctx, tx, "session.updated", r, watcherActor); err != nil {
			return err
		}
		if !ch.At.After(seen) {
			return nil
		}
		return s.unarchiveTree(ctx, tx, id)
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
		tag, err := tx.Exec(ctx, `INSERT INTO sessions (id, name, agent, state, root_session_id, creator, created_at, last_activity_at, origin, project_id)
			VALUES ($1, $2, $3, 'idle', $1, $4, $5, $6, 'unknown',
				COALESCE((SELECT project_id FROM runs WHERE session_id = $1 AND project_id IS NOT NULL ORDER BY id DESC LIMIT 1), $7)) ON CONFLICT (id) DO NOTHING`,
			ks.ID, s.o.Mask(ks.Name), ks.Agent.String(), creatorJSON(creator), ks.CreatedAt, ks.CreatedAt, s.projectID(ks.Agent.String()))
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
