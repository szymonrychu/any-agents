// Package store is the Postgres state of the console: the schema, the connection plumbing, the
// event log every change writes to, and the retention purge.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"github.com/szymonrychu/any-agents/internal/brand"
)

//go:embed migrations/*.sql
var migrations embed.FS

const maxConns = 20

// DB runs queries: a *pgxpool.Pool, or a pgx.Tx to run them in a transaction.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Open connects to the database and checks that it answers.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	cfg.MaxConns = maxConns
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := p.Ping(ctx); err != nil {
		p.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	return p, nil
}

// Migrate brings the schema to the newest version. Callers at the same time wait for each other.
func Migrate(ctx context.Context, url string) (err error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	db := stdlib.OpenDB(*cfg)
	defer func() { err = errors.Join(err, db.Close()) }()
	return migrate(ctx, db)
}

func migrate(ctx context.Context, db *sql.DB) error {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300)) // try every second for 5 minutes
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

// Ready fails while the database does not answer or its schema is older than this program.
func Ready(ctx context.Context, db DB) error {
	var at int64
	if err := db.QueryRow(ctx, "SELECT max(version_id) FROM goose_db_version WHERE is_applied").Scan(&at); err != nil {
		return err
	}
	if want := newest(); at < want {
		return fmt.Errorf("the schema is at %d, this program needs %d", at, want)
	}
	return nil
}

var newest = sync.OnceValue(func() int64 {
	files, _ := fs.Glob(migrations, "migrations/*.sql")
	var top int64
	for _, f := range files {
		n, _, _ := strings.Cut(path.Base(f), "_")
		v, _ := strconv.ParseInt(n, 10, 64)
		top = max(top, v)
	}
	return top
})

// InTx runs f in a transaction: commit when f returns nil, else rollback.
//
// A context from WithEpoch fences it: the transaction fails with ErrFenced, and commits nothing, when
// the term of the loop is over. Writes outside InTx (single statements such as a heartbeat) are not
// fenced; they change nothing another replica decides on.
func InTx(ctx context.Context, p *pgxpool.Pool, f func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		if err := fence(ctx, tx); err != nil {
			return err
		}
		return f(tx)
	})
}

// Lock waits for the advisory lock of key and holds it until the transaction ends.
func Lock(ctx context.Context, tx pgx.Tx, key string) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", brand.Name+":"+key)
	return err
}

// One reads a single row into T, pgx.ErrNoRows when there is none.
func One[T any](ctx context.Context, db DB, sql string, args ...any) (T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		var zero T
		return zero, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[T])
}

// Many reads all rows into []T.
func Many[T any](ctx context.Context, db DB, sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[T])
}
