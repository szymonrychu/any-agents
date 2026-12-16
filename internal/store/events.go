package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/szymonrychu/any-agents/internal/brand"
)

// EventsChannel is the NOTIFY channel that says "there are new events". It is only a hint:
// readers poll with their cursor as well, and the table is the truth.
var EventsChannel = strings.ReplaceAll(brand.Name, "-", "_") + "_events"

// Subject is what an event is about.
type Subject struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// NewEvent is an event to write.
type NewEvent struct {
	Type    string
	Subject Subject
	Actor   *Actor
	Data    any
}

// Event is a row of the event log. ID is the cursor of the SSE stream.
type Event struct {
	ID      int64           `json:"id"`
	Type    string          `json:"type"`
	At      time.Time       `json:"at"`
	Subject Subject         `json:"subject"`
	Actor   *Actor          `json:"actor,omitempty"`
	Data    json.RawMessage `json:"data"`
}

// AppendEvent writes an event in the transaction of the change it describes and sends the NOTIFY
// hint, which goes out at commit.
//
// Ids come from a sequence, and two transactions can take ids 9 and 10 and commit 10 first; a
// reader that saw 10 would move its cursor past 9 and never see it. AppendEvent therefore takes a
// transaction lock before it takes the id and keeps it until commit, so that ids are in commit
// order and every row below a visible id is visible too. The price is that transactions that
// write events commit one after the other: call AppendEvent as late as you can, after the
// statements that lock other rows, and keep the transaction short.
func AppendEvent(ctx context.Context, tx pgx.Tx, e NewEvent) (int64, error) {
	if err := Lock(ctx, tx, "events"); err != nil {
		return 0, fmt.Errorf("append event: %w", err)
	}
	data, err := json.Marshal(e.Data)
	if err != nil {
		return 0, fmt.Errorf("append event: %w", err)
	}
	if e.Data == nil {
		data = []byte("{}")
	}
	var actor []byte
	if e.Actor != nil {
		if actor, err = json.Marshal(e.Actor); err != nil {
			return 0, fmt.Errorf("append event: %w", err)
		}
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO events (type, at, subject_kind, subject_id, actor, data)
		VALUES ($1, now(), $2, $3, $4, $5) RETURNING id`,
		e.Type, e.Subject.Kind, e.Subject.ID, actor, data).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("append event: %w", err)
	}
	if _, err := tx.Exec(ctx, "SELECT pg_notify($1, $2)", EventsChannel, fmt.Sprint(id)); err != nil {
		return 0, fmt.Errorf("append event: %w", err)
	}
	return id, nil
}

// ListEvents returns up to limit committed events with an id above after, oldest first.
func ListEvents(ctx context.Context, db DB, after int64, limit int) ([]Event, error) {
	rows, err := db.Query(ctx, `SELECT id, type, at, subject_kind, subject_id, actor, data FROM events
		WHERE id > $1 ORDER BY id LIMIT $2`, after, limit)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var actor []byte
		if err := rows.Scan(&e.ID, &e.Type, &e.At, &e.Subject.Kind, &e.Subject.ID, &actor, &e.Data); err != nil {
			return nil, fmt.Errorf("list events: %w", err)
		}
		if actor != nil {
			e.Actor = new(Actor)
			if err := json.Unmarshal(actor, e.Actor); err != nil {
				return nil, fmt.Errorf("list events: %w", err)
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
