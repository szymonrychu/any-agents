// Package hooks serves the webhooks (contract.Webhooks): the Webhook objects in Kubernetes, the
// deliveries in Postgres, and the Sink that the webhook handler stores accepted deliveries in.
//
// New(Options) returns the Service and Sink() the webhook.Sink. Options: Pool and Queue (the
// database and the run queue), Access (reads of the Webhook objects), Resources (writes of them,
// which gives them the checks of a settings write), Settings (priority and grouping window of a
// RunPolicy, per run), Namespace (where Webhook objects and their Secrets live), AgentNamespace
// (where the Agents live), PublicURL (the base of /hooks/{name}), Retention (how long a delivery
// is kept, default 30 days; store.Purge removes it) and Log. There is no background loop.
//
// Storing a delivery, enqueueing the runs of its rules and writing the delivery.received event
// are one transaction: the delivery never exists without its runs, and a failure makes the
// handler answer 503 so the forge sends it again. A delivery is a duplicate when its id or the
// digest of its body was seen for that hook; a duplicate is dropped and answered like a new one.
// A delivery that no rule takes, and a body seen under another delivery id, get a row with outcome
// ignored and a reason, one insert and no event; such a row holds neither the delivery id nor a
// body key, so the forge sending it again is judged anew, and a failed write answers 503.
package hooks

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

// DefaultRetention is how long a delivery is kept.
const DefaultRetention = 30 * 24 * time.Hour

// Resources is what the service writes Webhook objects with: *resources.Service.
type Resources interface {
	ResourceApply(ctx context.Context, in contract.ResourceApplyIn) (contract.Resource, error)
	ResourceDelete(ctx context.Context, in contract.ResourceDeleteIn) (contract.Ack, error)
	PutSpec(ctx context.Context, kind, namespace, name string, spec map[string]any, version string) (contract.Resource, error)
}

// Settings gives the per-run settings of a RunPolicy: *controllers.Controllers.
type Settings interface {
	Settings(policy string) controllers.RunSettings
}

// Options configures New.
type Options struct {
	Pool           *pgxpool.Pool
	Queue          *queue.Service
	Access         *kube.Access
	Resources      Resources
	Settings       Settings
	Namespace      string
	AgentNamespace string
	PublicURL      string
	Retention      time.Duration
	ProjectOf      func(agent string) string
	CanWrite       func(agent, project string) bool
	CanBindGlobal  func(agent string) bool
	Log            *slog.Logger
}

// Service implements contract.Webhooks.
type Service struct {
	Options
}

var _ contract.Webhooks = (*Service)(nil)

// New checks the options and returns the service.
func New(o Options) (*Service, error) {
	if o.Pool == nil || o.Queue == nil || o.Access == nil || o.Resources == nil || o.Settings == nil || o.Namespace == "" || o.AgentNamespace == "" || o.PublicURL == "" {
		return nil, errors.New("hooks: Pool, Queue, Access, Resources, Settings, Namespace, AgentNamespace and PublicURL are required")
	}
	if o.Retention <= 0 {
		o.Retention = DefaultRetention
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	o.PublicURL = strings.TrimRight(o.PublicURL, "/")
	return &Service{Options: o}, nil
}

var _ webhook.Sink = (*sink)(nil)
