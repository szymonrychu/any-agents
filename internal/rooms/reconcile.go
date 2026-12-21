package rooms

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/store"
)

const nameTries = 5

// Reconciler makes any-messages match session_rooms. Pass is called by the leader every interval.
type Reconciler struct {
	Pool   *pgxpool.Pool
	Client Client
	// Scope is the agent and the project of a session, as sessions.Service.SessionScope tells them.
	Scope   func(ctx context.Context, session string) (agent, project string, err error)
	Trigger string
	Log     *slog.Logger
}

// Pass runs one round: resolve runs to sessions, allocate rooms for children that have none, open the
// rooms, join and remove members, archive the rooms that are due. A failed call is recorded on its
// row and tried again by the next pass; only a database error ends a pass.
func (r *Reconciler) Pass(ctx context.Context) error {
	for _, step := range []func(context.Context) error{r.resolve, r.allocate, r.open, r.join, r.leave, r.archive} {
		if err := step(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reconciler) resolve(ctx context.Context) error {
	return store.InTx(ctx, r.Pool, func(tx pgx.Tx) error {
		for _, q := range []string{
			`DELETE FROM session_room_members m USING runs r WHERE m.run_id = r.id AND m.session_id IS NULL AND r.session_id <> ''
				AND EXISTS (SELECT 1 FROM session_room_members o WHERE o.room_id = m.room_id AND o.session_id = r.session_id)`,
			`UPDATE session_room_members m SET session_id = r.session_id FROM runs r WHERE m.run_id = r.id AND m.session_id IS NULL AND r.session_id <> ''`,
			`UPDATE session_room_members m SET state = 'gone', error = 'the run ended without a session' WHERE m.session_id IS NULL AND m.state = 'pending'
				AND NOT EXISTS (SELECT 1 FROM runs r WHERE r.id = m.run_id AND r.state NOT IN ('succeeded', 'failed', 'cancelled'))`,
		} {
			if _, err := tx.Exec(ctx, q); err != nil {
				return err
			}
		}
		return nil
	})
}

type child struct {
	ID     string `db:"id"`
	Parent string `db:"parent"`
}

func (r *Reconciler) allocate(ctx context.Context) error {
	children, err := store.Many[child](ctx, r.Pool, `SELECT s.id, COALESCE(s.parent_session_id, NULLIF(r.parent_session_id, '')) AS parent
		FROM sessions s LEFT JOIN runs r ON r.id = s.run_id
		WHERE s.state NOT IN ('failed', 'crashed', 'deleted')
		AND COALESCE(s.parent_session_id, NULLIF(r.parent_session_id, '')) IS NOT NULL
		AND EXISTS (SELECT 1 FROM sessions p WHERE p.id = COALESCE(s.parent_session_id, NULLIF(r.parent_session_id, '')) AND p.state NOT IN ('failed', 'crashed', 'deleted'))
		AND NOT EXISTS (SELECT 1 FROM session_room_members m JOIN session_rooms o ON o.id = m.room_id
			WHERE m.session_id = s.id AND o.parent_session_id = COALESCE(s.parent_session_id, NULLIF(r.parent_session_id, ''))
			AND (o.state IN ('pending', 'open') OR m.state IN ('gone', 'refused')))`)
	if err != nil {
		return err
	}
	for _, c := range children {
		err := store.InTx(ctx, r.Pool, func(tx pgx.Tx) error {
			_, err := Allocate(ctx, tx, c.Parent, 0, c.ID)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *Reconciler) abandon(ctx context.Context, room Room, reason string) error {
	return store.InTx(ctx, r.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE session_rooms SET state = 'abandoned', error = $2 WHERE id = $1", room.ID, reason); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE session_room_members SET state = 'refused', error = $2 WHERE room_id = $1 AND state = 'pending'", room.ID, reason)
		return err
	})
}

func (r *Reconciler) scopeOf(ctx context.Context, room Room) (agent, project string, err error) {
	agent, project, err = r.Scope(ctx, room.Parent)
	if err == nil {
		return agent, project, nil
	}
	kids, qerr := store.Many[struct {
		Session string `db:"session_id"`
	}](ctx, r.Pool, "SELECT session_id FROM session_room_members WHERE room_id = $1 AND role = 'child' AND session_id IS NOT NULL ORDER BY id", room.ID)
	if qerr != nil {
		return "", "", qerr
	}
	for _, k := range kids {
		if _, project, kerr := r.Scope(ctx, k.Session); kerr == nil {
			return "", project, nil
		}
	}
	return "", "", err
}

func (r *Reconciler) open(ctx context.Context) error {
	pending, err := store.Many[Room](ctx, r.Pool, "SELECT "+roomCols+" FROM session_rooms WHERE state = 'pending' ORDER BY id")
	if err != nil {
		return err
	}
	for _, room := range pending {
		agent, project, err := r.scopeOf(ctx, room)
		if err != nil {
			if err := r.note(ctx, "session_rooms", room.ID, "the project of the room is unknown: "+err.Error()); err != nil {
				return err
			}
			continue
		}
		if project == config.GlobalProject {
			r.Log.Info("no room for a session bound to the project global", "parent", room.Parent)
			if err := r.abandon(ctx, room, "the project global has no any-messages tenant"); err != nil {
				return err
			}
			continue
		}
		if err := r.create(ctx, room, agent, project); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reconciler) create(ctx context.Context, room Room, agent, project string) error {
	topic := fmt.Sprintf("spawn room of %s session %s and the sessions it starts", agent, room.Parent)
	for range nameTries {
		out, text := r.Client.Create(ctx, project, room.Name, topic, true)
		switch out {
		case Done:
			_, err := r.Pool.Exec(ctx, "UPDATE session_rooms SET state = 'open', tenant = $2, error = '' WHERE id = $1 AND state = 'pending'", room.ID, project)
			return err
		case Taken:
			var err error
			if room, err = r.nextName(ctx, room); err != nil {
				return err
			}
		case Failed:
			return r.abandon(ctx, room, text)
		default:
			return r.note(ctx, "session_rooms", room.ID, text)
		}
	}
	return nil
}

func (r *Reconciler) nextName(ctx context.Context, room Room) (Room, error) {
	err := store.InTx(ctx, r.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT COALESCE(max(seq), 0) + 1 FROM session_rooms WHERE parent_session_id = $1", room.Parent).Scan(&room.Seq); err != nil {
			return err
		}
		room.Name = Name(room.Parent, room.Seq)
		_, err := tx.Exec(ctx, "UPDATE session_rooms SET seq = $2, name = $3 WHERE id = $1", room.ID, room.Seq, room.Name)
		return err
	})
	return room, err
}

func (r *Reconciler) note(ctx context.Context, table string, id int64, text string) error {
	_, err := r.Pool.Exec(ctx, "UPDATE "+table+" SET error = $2 WHERE id = $1", id, text)
	return err
}

type membership struct {
	ID      int64  `db:"id"`
	Session string `db:"session_id"`
	Name    string `db:"name"`
	Tenant  string `db:"tenant"`
}

func (r *Reconciler) join(ctx context.Context) error {
	due, err := store.Many[membership](ctx, r.Pool, `SELECT m.id, m.session_id, o.name, o.tenant FROM session_room_members m JOIN session_rooms o ON o.id = m.room_id
		WHERE m.session_id IS NOT NULL AND `+aliveMember+`
		AND ((o.state = 'open' AND m.state IN ('pending', 'removed')) OR (o.state IN ('archiving', 'archived') AND m.state = 'pending' AND m.role = 'child'))
		ORDER BY m.id`)
	if err != nil {
		return err
	}
	for _, m := range due {
		out, text := r.Client.Invite(ctx, m.Tenant, m.Name, m.Session, r.Trigger)
		to := ""
		switch out {
		case Done:
			to = MemberJoined
		case Gone:
			to = MemberGone
		case Refused, Failed:
			to = MemberRefused
		}
		if err := r.record(ctx, m.ID, to, text); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reconciler) record(ctx context.Context, id int64, to, text string) error {
	if to == "" {
		return r.note(ctx, "session_room_members", id, text)
	}
	if to == MemberJoined || to == MemberRemoved {
		text = ""
	}
	_, err := r.Pool.Exec(ctx, "UPDATE session_room_members SET state = $2, error = $3 WHERE id = $1", id, to, text)
	return err
}

func (r *Reconciler) leave(ctx context.Context) error {
	due, err := store.Many[membership](ctx, r.Pool, `SELECT m.id, m.session_id, o.name, o.tenant FROM session_room_members m JOIN session_rooms o ON o.id = m.room_id
		WHERE o.state = 'open' AND m.role = 'child' AND m.state = 'joined' AND m.session_id IS NOT NULL AND NOT `+aliveMember+` ORDER BY m.id`)
	if err != nil {
		return err
	}
	for _, m := range due {
		out, text := r.Client.Remove(ctx, m.Tenant, m.Name, m.Session)
		to := ""
		switch out {
		case Done:
			to = MemberRemoved
		case Retry:
		default:
			to = MemberRemoveFailed
		}
		if err := r.record(ctx, m.ID, to, text); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reconciler) archive(ctx context.Context) error {
	live, err := store.Many[struct {
		ID int64 `db:"id"`
	}](ctx, r.Pool, "SELECT id FROM session_rooms WHERE state IN ('pending', 'open') ORDER BY id")
	if err != nil {
		return err
	}
	for _, l := range live {
		if err := store.InTx(ctx, r.Pool, func(tx pgx.Tx) error {
			_, err := MarkArchiving(ctx, tx, l.ID)
			return err
		}); err != nil {
			return err
		}
	}
	rooms, err := store.Many[Room](ctx, r.Pool, "SELECT "+roomCols+" FROM session_rooms WHERE state = 'archiving' ORDER BY id")
	if err != nil {
		return err
	}
	for _, room := range rooms {
		out, text := r.Client.Archive(ctx, room.Tenant, room.Name)
		switch out {
		case Done:
			_, err = r.Pool.Exec(ctx, "UPDATE session_rooms SET state = 'archived', archived_at = now(), error = '' WHERE id = $1", room.ID)
		case Retry:
			err = r.note(ctx, "session_rooms", room.ID, text)
		default:
			_, err = r.Pool.Exec(ctx, "UPDATE session_rooms SET state = 'abandoned', error = $2 WHERE id = $1", room.ID, text)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
