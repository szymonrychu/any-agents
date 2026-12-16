package store

import (
	"context"
	"sync/atomic"
	"time"
)

// Clock reads the time of the database, so that every process that shares the database agrees on
// leases and windows. Tests move it with Advance; the zero Clock, and a nil one, show database
// time unchanged.
type Clock struct{ offset atomic.Int64 }

// Now returns the database time, plus what Advance added.
func (c *Clock) Now(ctx context.Context, db DB) (time.Time, error) {
	var now time.Time
	if err := db.QueryRow(ctx, "SELECT now()").Scan(&now); err != nil {
		return time.Time{}, err
	}
	if c == nil {
		return now, nil
	}
	return now.Add(time.Duration(c.offset.Load())), nil
}

// Advance moves the clock forward by d.
func (c *Clock) Advance(d time.Duration) { c.offset.Add(int64(d)) }
