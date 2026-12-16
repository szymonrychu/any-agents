package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/oidcsession"
)

// Logins keeps the web logins of internal/oidcsession. Every write compares on the version in one
// statement, so replicas share a login without a lock held over a network call.
type Logins struct{ db DB }

var _ oidcsession.Store = Logins{}

func NewLogins(db DB) Logins { return Logins{db} }

// nz is a time as a column value: NULL for none.
func nz(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

func (q Logins) Create(ctx context.Context, r oidcsession.Record) error {
	_, err := q.db.Exec(ctx, `INSERT INTO logins (id, version, data, refresh_at, expires_at, ends_at, lease_until, ended_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		r.ID, r.Version, r.Data, nz(r.RefreshAt), nz(r.ExpiresAt), nz(r.EndsAt), nz(r.LeaseUntil), nz(r.EndedAt))
	return err
}

func (q Logins) Get(ctx context.Context, id string) (oidcsession.Record, bool, error) {
	var r oidcsession.Record
	var refresh, expires, ends, lease, ended *time.Time
	err := q.db.QueryRow(ctx, `SELECT id, version, data, refresh_at, expires_at, ends_at, lease_until, ended_at FROM logins WHERE id = $1`, id).
		Scan(&r.ID, &r.Version, &r.Data, &refresh, &expires, &ends, &lease, &ended)
	if errors.Is(err, pgx.ErrNoRows) {
		return oidcsession.Record{}, false, nil
	}
	if err != nil {
		return oidcsession.Record{}, false, err
	}
	for _, f := range []struct {
		to   *time.Time
		from *time.Time
	}{{&r.RefreshAt, refresh}, {&r.ExpiresAt, expires}, {&r.EndsAt, ends}, {&r.LeaseUntil, lease}, {&r.EndedAt, ended}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	return r, true, nil
}

func (q Logins) one(ctx context.Context, query string, args ...any) (bool, error) {
	tag, err := q.db.Exec(ctx, query, args...)
	return tag.RowsAffected() == 1, err
}

func (q Logins) Lease(ctx context.Context, id string, version int64, now, until time.Time) (bool, error) {
	return q.one(ctx, `UPDATE logins SET lease_until = $1 WHERE id = $2 AND version = $3 AND ended_at IS NULL
		AND (lease_until IS NULL OR lease_until <= $4)`, until, id, version, now)
}

func (q Logins) Save(ctx context.Context, r oidcsession.Record) (bool, error) {
	return q.one(ctx, `UPDATE logins SET data = $1, version = version + 1, refresh_at = $2, expires_at = $3, ends_at = $4, lease_until = NULL
		WHERE id = $5 AND version = $6 AND ended_at IS NULL`, r.Data, nz(r.RefreshAt), nz(r.ExpiresAt), nz(r.EndsAt), r.ID, r.Version)
}

func (q Logins) End(ctx context.Context, id string, version int64, at time.Time, data string) (bool, error) {
	return q.one(ctx, `UPDATE logins SET data = $1, version = version + 1, ended_at = $2, lease_until = NULL
		WHERE id = $3 AND version = $4 AND ended_at IS NULL`, data, at, id, version)
}

func (q Logins) Delete(ctx context.Context, id string) error {
	_, err := q.db.Exec(ctx, `DELETE FROM logins WHERE id = $1`, id)
	return err
}

func (q Logins) Purge(ctx context.Context, before time.Time) error {
	_, err := q.db.Exec(ctx, `DELETE FROM logins WHERE ended_at < $1 OR ends_at < $1`, before)
	return err
}
