package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrFenced is returned when a leader-only loop tries to write after another replica took the lead.
var ErrFenced = errors.New("this replica is not the leader any more")

type epochKey struct{}

// WithEpoch marks ctx as the context of a leader-only loop of the term with the epoch. InTx then
// refuses to commit for it once the epoch has moved on.
func WithEpoch(ctx context.Context, epoch int64) context.Context {
	return context.WithValue(ctx, epochKey{}, epoch)
}

func epochOf(ctx context.Context) (int64, bool) {
	e, ok := ctx.Value(epochKey{}).(int64)
	return e, ok
}

// ErrEpochHeld is returned when a transaction of the previous leader kept the epoch locked for as
// long as TakeEpoch waits. Nothing changed; the caller can stand for the lead again.
var ErrEpochHeld = errors.New("a transaction of the previous leader is still open")

// Beginner starts a transaction: a *pgx.Conn or a *pgxpool.Pool.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// TakeEpoch gives up a try after epochLockTimeout, so that the candidate notices a context that ended
// or a connection that died, and makes epochTries tries.
const (
	epochLockTimeout = "1s"
	epochTries       = 5
	lockNotAvailable = "55P03"
)

// TakeEpoch starts a term: it adds one to the epoch and returns it. Call it on the connection that
// holds the leader lock. It waits for transactions of the previous leader that are still open, for
// a limited time: then it fails with ErrEpochHeld.
func TakeEpoch(ctx context.Context, db Beginner, holder string) (int64, error) {
	for range epochTries {
		var e int64
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '"+epochLockTimeout+"'"); err != nil {
				return err
			}
			return tx.QueryRow(ctx, "UPDATE leader_epoch SET epoch = epoch + 1, holder = $1, at = now() RETURNING epoch", holder).Scan(&e)
		})
		if pe, ok := errors.AsType[*pgconn.PgError](err); ok && pe.Code == lockNotAvailable {
			continue
		}
		return e, err
	}
	return 0, ErrEpochHeld
}

// CurrentEpoch reads the epoch.
func CurrentEpoch(ctx context.Context, db DB) (int64, error) {
	var e int64
	err := db.QueryRow(ctx, "SELECT epoch FROM leader_epoch").Scan(&e)
	return e, err
}

// CheckEpoch fails with ErrFenced when ctx belongs to a leader-only loop of a term that is over.
// Call it directly before an effect outside the database, such as a call that changes kagent. It is
// a check, not a lock: the effect can still happen just after the lead is lost, which is why such
// effects must be safe to repeat (messages carry a fixed id) and why the new leader reads the
// state again before it acts.
func CheckEpoch(ctx context.Context, db DB) error {
	want, ok := epochOf(ctx)
	if !ok {
		return nil
	}
	got, err := CurrentEpoch(ctx, db)
	if err != nil {
		return fmt.Errorf("check the leader epoch: %w", err)
	}
	if got != want {
		return ErrFenced
	}
	return nil
}

// fence takes a share lock on the epoch row inside a transaction of a leader-only loop.
func fence(ctx context.Context, tx pgx.Tx) error {
	want, ok := epochOf(ctx)
	if !ok {
		return nil
	}
	var got int64
	if err := tx.QueryRow(ctx, "SELECT epoch FROM leader_epoch FOR SHARE").Scan(&got); err != nil {
		return fmt.Errorf("check the leader epoch: %w", err)
	}
	if got != want {
		return ErrFenced
	}
	return nil
}
