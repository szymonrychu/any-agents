package store

import (
	"context"
	"time"
)

// Beat records that a background loop finished a round just now.
func Beat(ctx context.Context, db DB, name, owner string) error {
	_, err := db.Exec(ctx, `INSERT INTO loop_beats (name, owner, at) VALUES ($1, $2, now())
		ON CONFLICT (name) DO UPDATE SET owner = EXCLUDED.owner, at = EXCLUDED.at`, name, owner)
	return err
}

// BeatRow is the last round of one loop.
type BeatRow struct {
	Name  string    `db:"name"`
	Owner string    `db:"owner"`
	At    time.Time `db:"at"`
	// Age is how long ago the round was, by the database clock.
	Age time.Duration `db:"-"`
}

// Beats lists the loops with the age of their last round.
func Beats(ctx context.Context, db DB) ([]BeatRow, error) {
	type row struct {
		Name string    `db:"name"`
		Own  string    `db:"owner"`
		At   time.Time `db:"at"`
		Secs float64   `db:"secs"`
	}
	rows, err := Many[row](ctx, db, "SELECT name, owner, at, extract(epoch FROM now() - at)::float8 AS secs FROM loop_beats ORDER BY name")
	if err != nil {
		return nil, err
	}
	out := make([]BeatRow, len(rows))
	for i, r := range rows {
		out[i] = BeatRow{Name: r.Name, Owner: r.Own, At: r.At, Age: time.Duration(r.Secs * float64(time.Second))}
	}
	return out, nil
}
