package projects

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/config"
)

const (
	cacheTTL = 15 * time.Second
	staleTTL = 60 * time.Second
	readWait = 5 * time.Second
)

type Row struct {
	ID           string
	Title        string
	Repositories config.ProjectRepositories
	Agents       []string
}

type Store struct {
	pool *pgxpool.Pool
	now  func() time.Time

	mu      sync.Mutex
	rows    []Row
	good    time.Time
	fetched time.Time
	have    bool
}

func NewStore(pool *pgxpool.Pool, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{pool: pool, now: now}
}

func (s *Store) Invalidate() {
	s.mu.Lock()
	s.fetched = time.Time{}
	s.mu.Unlock()
}

func (s *Store) Rows(ctx context.Context) ([]Row, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.have && now.Sub(s.fetched) < cacheTTL {
		return s.rows, true
	}
	rows, err := s.load(ctx)
	if err == nil {
		s.rows, s.good, s.fetched, s.have = rows, now, now, true
		return rows, true
	}
	s.fetched = now
	if s.have && now.Sub(s.good) <= staleTTL {
		return s.rows, true
	}
	s.rows, s.have = nil, false
	return nil, false
}

func (s *Store) Fresh(ctx context.Context) ([]Row, error) {
	return s.load(ctx)
}

func (s *Store) load(ctx context.Context) ([]Row, error) {
	ctx, cancel := context.WithTimeout(ctx, readWait)
	defer cancel()
	list, err := s.pool.Query(ctx, "SELECT id, title FROM projects ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer list.Close()
	var rows []Row
	index := map[string]int{}
	for list.Next() {
		var r Row
		if err := list.Scan(&r.ID, &r.Title); err != nil {
			return nil, err
		}
		index[r.ID] = len(rows)
		rows = append(rows, r)
	}
	if err := list.Err(); err != nil {
		return nil, err
	}
	repos, err := s.pool.Query(ctx, "SELECT project_id, forge, path FROM project_repositories ORDER BY project_id, forge, path")
	if err != nil {
		return nil, err
	}
	defer repos.Close()
	for repos.Next() {
		var id, forge, path string
		if err := repos.Scan(&id, &forge, &path); err != nil {
			return nil, err
		}
		i, ok := index[id]
		if !ok {
			continue
		}
		if forge == "gitlab" {
			rows[i].Repositories.GitLab = append(rows[i].Repositories.GitLab, path)
		} else {
			rows[i].Repositories.GitHub = append(rows[i].Repositories.GitHub, path)
		}
	}
	if err := repos.Err(); err != nil {
		return nil, err
	}
	agents, err := s.pool.Query(ctx, "SELECT project_id, agent FROM project_agents ORDER BY project_id, agent")
	if err != nil {
		return nil, err
	}
	defer agents.Close()
	for agents.Next() {
		var id, agent string
		if err := agents.Scan(&id, &agent); err != nil {
			return nil, err
		}
		if i, ok := index[id]; ok {
			rows[i].Agents = append(rows[i].Agents, agent)
		}
	}
	return rows, agents.Err()
}
