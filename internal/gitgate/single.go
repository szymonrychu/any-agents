package gitgate

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/brand"
)

// errOther says that this process must not be a gate.
var errOther = errors.New("gitgate: another gate uses this database, exactly one process may")

// single is the lock that makes this process the only gate of its database. It
// belongs to a connection of its own, so Postgres frees it when the process dies.
type single struct {
	config *pgx.ConnConfig
	mu     sync.Mutex
	conn   *pgx.Conn
}

const singleKey = brand.Name + ":git-gate"

// hold makes sure that the lock is held, and takes it again when the
// connection broke. It returns errOther when somebody else has it.
func (s *single) hold(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		if err := s.conn.Ping(ctx); err == nil {
			return nil
		}
		s.drop()
	}
	conn, err := pgx.ConnectConfig(ctx, s.config)
	if err != nil {
		return err
	}
	s.conn = conn
	var got bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended($1, 0))", singleKey).Scan(&got); err != nil {
		s.drop()
		return err
	}
	if !got {
		s.drop()
		return errOther
	}
	return nil
}

// release gives the lock back before it returns.
func (s *single) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		s.drop()
	}
}

func (s *single) drop() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = s.conn.Exec(ctx, "SELECT pg_advisory_unlock_all()") // closing alone frees it a moment later
	_ = s.conn.Close(ctx)
	s.conn = nil
}
