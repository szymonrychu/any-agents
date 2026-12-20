package controllers

import (
	"context"
	"errors"
	"log/slog"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/upstream"
)

// ToolSyncOptions configures NewToolSync. Catalogue lists the tools of every server; Sync replaces the tool set
// of one server in any-skills.
type ToolSyncOptions struct {
	Catalogue func(ctx context.Context) ([]contract.CatalogueTool, error)
	Sync      func(ctx context.Context, server string, tools []upstream.ToolIn) error
	Log       *slog.Logger
}

// ToolSync pushes the tool catalogue to any-skills, one server at a time.
type ToolSync struct{ ToolSyncOptions }

// NewToolSync builds the pusher; Pass runs one pass.
func NewToolSync(o ToolSyncOptions) *ToolSync {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &ToolSync{o}
}

// Pass sends every server of the catalogue. A server that fails is logged and reported in the returned error,
// and does not stop the others.
func (s *ToolSync) Pass(ctx context.Context) error {
	all, err := s.Catalogue(ctx)
	if err != nil {
		return err
	}
	var order []string
	byServer := map[string][]upstream.ToolIn{}
	for _, t := range all {
		if _, ok := byServer[t.Server]; !ok {
			order = append(order, t.Server)
		}
		byServer[t.Server] = append(byServer[t.Server], upstream.ToolIn{Name: t.Name, Description: t.Description, Formerly: t.Formerly})
	}
	var errs []error
	for _, server := range order {
		if err := s.Sync(ctx, server, byServer[server]); err != nil {
			s.Log.Warn("tool sync", "server", server, "err", kube.Safe(err.Error()))
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
