// Package rooms gives a session and the sessions it starts one any-messages room. The state is in
// session_rooms and session_room_members; run_create allocates the room (Allocate) and a leader loop
// (Reconciler) makes any-messages match it, so no write path of a session calls any-messages.
package rooms

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/store"
)

// The states of a room and of a member.
const (
	RoomPending   = "pending"
	RoomOpen      = "open"
	RoomArchiving = "archiving"
	RoomArchived  = "archived"
	RoomAbandoned = "abandoned"

	MemberPending      = "pending"
	MemberJoined       = "joined"
	MemberRemoved      = "removed"
	MemberGone         = "gone"
	MemberRefused      = "refused"
	MemberRemoveFailed = "remove_failed"

	RoleParent = "parent"
	RoleChild  = "child"
)

// Room is a row of session_rooms.
type Room struct {
	ID     int64  `db:"id"`
	Parent string `db:"parent_session_id"`
	Tenant string `db:"tenant"`
	Name   string `db:"name"`
	Seq    int    `db:"seq"`
	State  string `db:"state"`
	Error  string `db:"error"`
}

// Member is a row of session_room_members.
type Member struct {
	ID        int64   `db:"id"`
	RoomID    int64   `db:"room_id"`
	RunID     *int64  `db:"run_id"`
	SessionID *string `db:"session_id"`
	Role      string  `db:"role"`
	State     string  `db:"state"`
	Error     string  `db:"error"`
}

const roomCols = "id, parent_session_id, tenant, name, seq, state, error"

// endedSession is true for a session id that is missing or in a state that is final (D6).
const endedSession = `NOT EXISTS (SELECT 1 FROM sessions s WHERE s.id = %s AND s.state NOT IN ('failed', 'crashed', 'deleted'))`

// aliveMember holds for a member (alias m) whose session is alive, or that has no session yet and whose run is not over.
const aliveMember = `((m.session_id IS NOT NULL AND EXISTS (SELECT 1 FROM sessions s WHERE s.id = m.session_id AND s.state NOT IN ('failed', 'crashed', 'deleted')))
	OR (m.session_id IS NULL AND EXISTS (SELECT 1 FROM runs r WHERE r.id = m.run_id AND r.state NOT IN ('succeeded', 'failed', 'cancelled'))))`

// Allocate puts a child, keyed by run (runID > 0) or by session, into the live room of parent and
// opens the room when there is none. It never fails on a race: a conflict means another transaction
// made the room, which is joined.
func Allocate(ctx context.Context, tx pgx.Tx, parent string, runID int64, sessionID string) (Room, error) {
	for range 3 {
		var seq int
		if err := tx.QueryRow(ctx, "SELECT COALESCE(max(seq), 0) + 1 FROM session_rooms WHERE parent_session_id = $1", parent).Scan(&seq); err != nil {
			return Room{}, err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO session_rooms (parent_session_id, seq, name, state) VALUES ($1, $2, $3, 'pending') ON CONFLICT DO NOTHING",
			parent, seq, Name(parent, seq)); err != nil {
			return Room{}, err
		}
		room, err := store.One[Room](ctx, tx, "SELECT "+roomCols+" FROM session_rooms WHERE parent_session_id = $1 AND state IN ('pending', 'open') FOR UPDATE", parent)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return Room{}, err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO session_room_members (room_id, session_id, role) VALUES ($1, $2, 'parent') ON CONFLICT DO NOTHING", room.ID, parent); err != nil {
			return Room{}, err
		}
		if runID > 0 {
			_, err = tx.Exec(ctx, "INSERT INTO session_room_members (room_id, run_id, role) VALUES ($1, $2, 'child') ON CONFLICT DO NOTHING", room.ID, runID)
		} else {
			_, err = tx.Exec(ctx, "INSERT INTO session_room_members (room_id, session_id, role) VALUES ($1, $2, 'child') ON CONFLICT DO NOTHING", room.ID, sessionID)
		}
		return room, err
	}
	return Room{}, fmt.Errorf("rooms: no live room for %s", parent)
}

// RoomOfRun is the name of the room of a child run; empty when there is none or it was abandoned.
func RoomOfRun(ctx context.Context, db store.DB, runID int64) (string, error) {
	var name string
	err := db.QueryRow(ctx, `SELECT r.name FROM session_room_members m JOIN session_rooms r ON r.id = m.room_id
		WHERE m.run_id = $1 AND m.role = 'child' AND r.state <> 'abandoned'`, runID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// ParentOf is the session that started a session: the parent of its row, else the parent its run
// recorded, which survives the delete of the parent. Empty for a session nobody started.
func ParentOf(ctx context.Context, db store.DB, sessionID string) (string, error) {
	var parent string
	err := db.QueryRow(ctx, `SELECT COALESCE(s.parent_session_id, NULLIF(r.parent_session_id, ''), '') FROM sessions s
		LEFT JOIN runs r ON r.id = s.run_id WHERE s.id = $1`, sessionID).Scan(&parent)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return parent, err
}

// Ended says whether a session is over for a room: failed, crashed or deleted, or its row is gone.
func Ended(ctx context.Context, db store.DB, sessionID string) (ended bool, err error) {
	err = db.QueryRow(ctx, "SELECT "+fmt.Sprintf(endedSession, "$1"), sessionID).Scan(&ended)
	return ended, err
}

// MarkArchiving counts under the lock of the room row and, when the room is due, moves it: an open
// room whose parent ended or that has no alive child goes to archiving (out of the live index, so
// Allocate opens a new room), and a pending room without a child goes to abandoned. It returns the
// new state, empty when nothing changed.
func MarkArchiving(ctx context.Context, tx pgx.Tx, roomID int64) (string, error) {
	room, err := store.One[Room](ctx, tx, "SELECT "+roomCols+" FROM session_rooms WHERE id = $1 FOR UPDATE", roomID)
	if err != nil {
		return "", err
	}
	if room.State != RoomPending && room.State != RoomOpen {
		return "", nil
	}
	var alive int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM session_room_members m WHERE m.room_id = $1 AND m.role = 'child'
		AND m.state NOT IN ('gone', 'refused') AND `+aliveMember, roomID).Scan(&alive); err != nil {
		return "", err
	}
	ended, err := Ended(ctx, tx, room.Parent)
	if err != nil {
		return "", err
	}
	to := ""
	switch {
	case room.State == RoomPending && alive == 0:
		to = RoomAbandoned
	case room.State == RoomOpen && (ended || alive == 0):
		to = RoomArchiving
	}
	if to == "" {
		return "", nil
	}
	_, err = tx.Exec(ctx, "UPDATE session_rooms SET state = $2 WHERE id = $1", roomID, to)
	return to, err
}
