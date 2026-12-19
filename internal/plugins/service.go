package plugins

import (
	"context"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

type PluginScanner interface {
	Scan(ctx context.Context, repo, ref, path string) (Scanned, error)
}

type Options struct {
	Pool    *pgxpool.Pool
	Clock   *store.Clock
	Scanner PluginScanner

	Access     *kube.Access
	Namespaces []string
}

type Service struct{ o Options }

func New(o Options) *Service {
	if o.Pool == nil || o.Clock == nil || o.Scanner == nil || o.Access == nil || len(o.Namespaces) == 0 {
		panic("plugins: Pool, Clock, Scanner, Access and Namespaces are required")
	}
	return &Service{o: o}
}

func (s *Service) PluginScan(ctx context.Context, in contract.PluginScanIn) (contract.PluginScanned, error) {
	sc, err := s.o.Scanner.Scan(ctx, in.Repo, in.Ref, in.Path)
	if err != nil {
		return contract.PluginScanned{}, err
	}
	return scanned(sc), nil
}

func scanned(sc Scanned) contract.PluginScanned {
	return contract.PluginScanned{Repo: sc.Repo, Ref: sc.Ref, Commit: sc.Commit, Path: sc.Path, Name: sc.Name, Description: sc.Description, Skills: sc.Skills}
}

func (s *Service) PluginAdd(ctx context.Context, in contract.PluginAddIn) (contract.Plugin, error) {
	a, ok := ops.ActorFrom(ctx)
	if !ok {
		return contract.Plugin{}, ops.Unauthenticated("no identity")
	}
	sc, err := s.o.Scanner.Scan(ctx, in.Repo, in.Ref, in.Path)
	if err != nil {
		return contract.Plugin{}, err
	}
	now, err := s.o.Clock.Now(ctx, s.o.Pool)
	if err != nil {
		return contract.Plugin{}, err
	}
	by := a.Name
	if by == "" {
		by = a.Subject
	}
	return insert(ctx, s.o.Pool, sc, by, now)
}

func (s *Service) PluginList(ctx context.Context, in contract.PluginListIn) (ops.List[contract.Plugin], error) {
	out := ops.List[contract.Plugin]{Items: []contract.Plugin{}}
	limit := in.Limit.Or(ops.DefaultLimit)
	var before int64 = 1<<62 - 1
	if in.Cursor != "" {
		id, err := strconv.ParseInt(in.Cursor, 10, 64)
		if err != nil || id < 1 {
			return out, ops.Invalid("the cursor is not valid")
		}
		before = id
	}
	items, err := list(ctx, s.o.Pool, before, limit+1)
	if err != nil {
		return out, err
	}
	if len(items) > limit {
		items = items[:limit]
		out.NextCursor = items[limit-1].ID
	}
	out.Items = items
	return out, nil
}

func (s *Service) PluginGet(ctx context.Context, in contract.PluginIDIn) (contract.Plugin, error) {
	id, err := parseID(in.ID)
	if err != nil {
		return contract.Plugin{}, err
	}
	return get(ctx, s.o.Pool, id)
}

func (s *Service) PluginDelete(ctx context.Context, in contract.PluginDeleteIn) (contract.Ack, error) {
	id, err := parseID(in.ID)
	if err != nil {
		return contract.Ack{}, err
	}
	usage, err := s.usage(ctx, id)
	if err != nil {
		return contract.Ack{}, err
	}
	if users := usage.names(); len(users) > 0 {
		return contract.Ack{}, ops.PreconditionFailed("the plugin is used by %s; remove it from them first", strings.Join(users, ", "))
	}
	if err := remove(ctx, s.o.Pool, id); err != nil {
		return contract.Ack{}, err
	}
	return contract.Ack{OK: true}, nil
}
