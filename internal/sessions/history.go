package sessions

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

var errKagentAway = errors.New("kagent did not give the history")

// fetchHistory stores the turns kagent has of a session this service did not start. It runs again when the
// session changed after the last fetch, which is marked with the newest kagent time that was read. The watcher
// calls it before the first item of a run so that history gets the lower seq; a read calls it too.
func (s *Service) fetchHistory(ctx context.Context, id string) error {
	var origin string
	var done *time.Time
	var seen time.Time
	if err := s.o.Pool.QueryRow(ctx, "SELECT origin, history_fetched_at, last_activity_at FROM sessions WHERE id = $1", id).Scan(&origin, &done, &seen); err != nil ||
		origin != "unknown" || (done != nil && !seen.After(*done)) {
		return err
	}
	var items []transcript.Item
	mark := seen
	gone := false
	token := ""
	for {
		page, err := s.o.Kagent.ListTurns(ctx, id, kagent.ListTurnsOptions{PageToken: token, Limit: 100})
		if errors.Is(err, kagent.ErrSessionGone) {
			gone = true
			break
		}
		if err != nil {
			return errors.Join(errKagentAway, kagentErr(err))
		}
		for _, t := range page.Turns {
			items = append(items, transcript.FromTask(t.Task, transcript.Options{})...)
			if t.At.After(mark) {
				mark = t.At
			}
		}
		if token = page.NextToken; token == "" {
			break
		}
	}
	if gone {
		mark = time.Now()
	}
	items = recent(items, s.o.TranscriptRetention, time.Now())
	err := store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT history_fetched_at FROM sessions WHERE id = $1 FOR UPDATE", id).Scan(&done); err != nil || (done != nil && !mark.After(*done)) {
			return err
		}
		if err := s.putIn(ctx, tx, id, items, false); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE sessions SET history_fetched_at = $2 WHERE id = $1", id, mark)
		return err
	})
	if err == nil && !gone {
		notify(ctx, s.o.Pool, id)
	}
	return err
}

// recent leaves out the items past the retention, so that what the retention purged does not come back.
func recent(items []transcript.Item, keep time.Duration, now time.Time) []transcript.Item {
	if keep <= 0 {
		return items
	}
	var out []transcript.Item
	for _, it := range items {
		if it.At.IsZero() || it.At.After(now.Add(-keep)) {
			out = append(out, it)
		}
	}
	return out
}
