// Package agenttools holds the set of operations that kagent agents may call (contract.AgentToolSettings)
// and answers the registry's gate (ops.AgentGate).
//
// New(Options) returns the Service. Pool is the database; Operations lists the registry's operations, only
// the AllowAgent ones can be in the set. Without a saved set the default is read-only plus run_create and session_send.
// The set is cached in memory: AgentToolsPut replaces it, and a short TTL covers a second replica.
package agenttools

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// Default is the set of operations agents may call until someone saves another.
var Default = []string{"agent_list", "project_list", "run_create", "run_fanout", "run_get", "run_list", "session_get", "session_items", "session_list", "session_search", "session_send", "session_tool_stats", "template_skills_add", "template_skills_list", "template_skills_remove", "tool_catalogue_list"}

const cacheTTL = 15 * time.Second

// Options configure New.
type Options struct {
	Pool       *pgxpool.Pool
	Operations func() []*ops.Operation
	Log        *slog.Logger
}

// Service implements contract.AgentToolSettings and ops.AgentGate.
type Service struct {
	o Options

	mu      sync.Mutex
	set     map[string]bool
	expires time.Time
}

var (
	_ contract.AgentToolSettings = (*Service)(nil)
	_ ops.AgentGate              = (*Service)(nil)
)

// New returns the service.
func New(o Options) *Service {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{o: o}
}

func (s *Service) enabled(ctx context.Context) (map[string]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.set != nil && time.Now().Before(s.expires) {
		return s.set, nil
	}
	names := Default
	var raw []byte
	err := s.o.Pool.QueryRow(ctx, "SELECT enabled FROM agent_tool_settings").Scan(&raw)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return nil, err
	default:
		names = nil
		if err := json.Unmarshal(raw, &names); err != nil {
			return nil, err
		}
	}
	renamed := s.renamed()
	s.set = make(map[string]bool, len(names))
	for _, n := range names {
		s.set[renamed(n)] = true
	}
	s.expires = time.Now().Add(cacheTTL)
	return s.set, nil
}

// renamed maps a name an operation had before a rename to its current name; other names stay.
func (s *Service) renamed() func(string) string {
	current := map[string]string{}
	for _, op := range s.o.Operations() {
		for _, old := range op.Formerly {
			current[old] = op.Name
		}
	}
	return func(n string) string {
		if c, ok := current[n]; ok {
			return c
		}
		return n
	}
}

// AgentToolEnabled implements ops.AgentGate.
func (s *Service) AgentToolEnabled(ctx context.Context, name string) (bool, error) {
	set, err := s.enabled(ctx)
	return set[name], err
}

func (s *Service) list(ctx context.Context) (contract.AgentToolList, error) {
	set, err := s.enabled(ctx)
	if err != nil {
		s.o.Log.ErrorContext(ctx, "reading the agent tool settings failed", "error", err)
		return contract.AgentToolList{}, ops.Unavailable("the agent tool settings cannot be read")
	}
	out := contract.AgentToolList{Tools: []contract.AgentTool{}}
	for _, op := range s.o.Operations() {
		if op.AllowAgent && !op.AgentUngated {
			out.Tools = append(out.Tools, contract.AgentTool{Name: op.Name, Kind: op.Kind, Summary: op.Summary, Enabled: set[op.Name]})
		}
	}
	slices.SortFunc(out.Tools, func(a, b contract.AgentTool) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// AgentToolsGet implements contract.AgentToolSettings.
func (s *Service) AgentToolsGet(ctx context.Context, _ contract.None) (contract.AgentToolList, error) {
	return s.list(ctx)
}

// AgentToolsPut implements contract.AgentToolSettings.
func (s *Service) AgentToolsPut(ctx context.Context, in contract.AgentToolsPutIn) (contract.AgentToolList, error) {
	callable := map[string]bool{}
	for _, op := range s.o.Operations() {
		if op.AllowAgent && !op.AgentUngated {
			callable[op.Name] = true
		}
	}
	renamed := s.renamed()
	names := make([]string, 0, len(in.Enabled))
	for _, n := range in.Enabled {
		n = renamed(n)
		if !callable[n] {
			return contract.AgentToolList{}, ops.Invalid("enabled: %q is not an operation that agents can call", n)
		}
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	raw, _ := json.Marshal(names)
	if _, err := s.o.Pool.Exec(ctx, "INSERT INTO agent_tool_settings (enabled) VALUES ($1) ON CONFLICT (id) DO UPDATE SET enabled = $1, updated_at = now()", raw); err != nil {
		s.o.Log.ErrorContext(ctx, "saving the agent tool settings failed", "error", err)
		return contract.AgentToolList{}, ops.Unavailable("the agent tool settings cannot be saved")
	}
	s.mu.Lock()
	s.set = nil
	s.mu.Unlock()
	return s.list(ctx)
}
