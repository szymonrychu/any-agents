package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"k8s.io/client-go/rest"

	"github.com/szymonrychu/any-agents/internal/agenttools"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/events"
	"github.com/szymonrychu/any-agents/internal/forgecalls"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/reach"
	"github.com/szymonrychu/any-agents/internal/runs"
	"github.com/szymonrychu/any-agents/internal/schedules"
	"github.com/szymonrychu/any-agents/internal/server"
	"github.com/szymonrychu/any-agents/internal/sessions"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/system"
	"github.com/szymonrychu/any-agents/internal/transcript"
	"github.com/szymonrychu/any-agents/internal/ttl"
	"github.com/szymonrychu/any-agents/internal/upstream"
)

// Options are what the caller decides; everything else comes from the configuration.
type Options struct {
	Log *slog.Logger
	// Dispatcher changes the dispatcher, for tests (a crash hook, an owner name).
	Dispatcher []queue.DispatcherOption
	// LeaderRetry and LeaderCheck change the pace of the leader election, for tests.
	LeaderRetry, LeaderCheck time.Duration
	Kubernetes               *rest.Config
	// ForgeGate wraps the gate that the forge operation reads from, for tests and the development service.
	ForgeGate func(forgecalls.Gate) forgecalls.Gate
}

// App is the composed service.
type App struct {
	Config     *config.Config
	Log        *slog.Logger
	Pool       *pgxpool.Pool
	Services   Services
	Registry   *ops.Registry
	Server     *server.Server
	Leader     *Leader
	Clock      *store.Clock
	Queue      *queue.Service
	Runs       *runs.Service
	Sessions   *sessions.Service
	Projects   *projects.Service
	AgentTools *agenttools.Service
	Kagent     *kagent.Client
	Capacity   *kagent.CapacitySource
	Reach      *reach.Record
	Hub        *events.Hub
	Events     *events.Log
	Upstream   *upstream.Proxy

	Controllers *controllers.Controllers
	Schedules   *schedules.Service

	forge       net.Listener
	forgeServer *http.Server
	forgeCalls  *forgecalls.Service

	deliver       net.Listener
	deliverServer *http.Server
	feed          net.Listener
	feedServer    *http.Server

	webhooks      net.Listener
	webhookServer *http.Server

	metrics      net.Addr
	metricsCache ttl.Cache[string]

	mu     sync.Mutex
	loops  []Loop
	cancel context.CancelFunc
	done   chan struct{}
	closes []func()
	wrap   func(http.Handler) http.Handler
	public func(http.Handler) http.Handler
}

// New connects to the database, migrates it, and composes the areas. It does not start the loops
// and does not listen: see Start and Handler.
func New(ctx context.Context, cfg *config.Config, o Options) (*App, error) {
	if err := cfg.Require(); err != nil {
		return nil, err
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	pool, err := openDatabase(ctx, cfg)
	if err != nil {
		return nil, err
	}
	a := &App{Config: cfg, Log: o.Log, Pool: pool, Services: NewServices()}
	a.closes = append(a.closes, pool.Close)
	a.Leader = NewLeader(LeaderOptions{URL: cfg.Database.URL.Plain(), Log: o.Log, Loops: a.currentLoops, Retry: o.LeaderRetry, Check: o.LeaderCheck})

	if err := a.compose(ctx, o); err != nil {
		a.Close()
		return nil, err
	}
	a.Registry = ops.NewRegistry(ops.Options{Logger: o.Log, AgentGate: a.AgentTools, Auditor: system.NewAuditor(pool, o.Log, transcript.Mask)})
	if err := contract.Register(a.Registry, a.Services); err != nil {
		a.Close()
		return nil, err
	}
	if err := a.firstStart(ctx); err != nil {
		a.Close()
		return nil, err
	}
	if err := a.serve(); err != nil {
		a.Close()
		return nil, err
	}
	return a, nil
}

func openDatabase(ctx context.Context, cfg *config.Config) (*pgxpool.Pool, error) {
	url := cfg.Database.URL.Plain()
	if err := store.Migrate(ctx, url); err != nil {
		return nil, errors.New(cfg.Scrub(err.Error()))
	}
	pool, err := store.Open(ctx, url)
	if err != nil {
		return nil, errors.New(cfg.Scrub(err.Error()))
	}
	if err := CheckDirect(ctx, url); err != nil {
		pool.Close()
		return nil, errors.New(cfg.Scrub(err.Error()))
	}
	return pool, nil
}

// AddLoop adds a background job of the leader. Call it while composing, before Start.
func (a *App) AddLoop(l Loop) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.loops = append(a.loops, l)
}

func (a *App) currentLoops() []Loop {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Loop(nil), a.loops...)
}

// OnClose registers f to run, last registered first, when the App is closed.
func (a *App) OnClose(f func()) { a.closes = append(a.closes, f) }

// Handler serves every identity: it is the one of the agents listener.
func (a *App) Handler() http.Handler { return a.wrap(a.Server.Handler()) }

// PublicHandler is Handler for the public listener, which refuses an agent identity.
func (a *App) PublicHandler() http.Handler { return a.public(a.wrap(a.Server.Handler())) }

// Start begins to contest the leadership; the loops run on the replica that holds it. It returns at
// once. Stop ends it.
func (a *App) Start(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		return
	}
	ctx, a.cancel = context.WithCancel(ctx)
	a.done = make(chan struct{})
	if err := a.serveMetrics(ctx); err != nil {
		a.Log.Error("metrics listener", "err", err)
	}
	go func() {
		defer close(a.done)
		var wg sync.WaitGroup
		wg.Go(func() { a.Hub.Run(ctx) })
		wg.Go(func() { a.runCluster(ctx) })
		wg.Go(func() { a.runWebhooks(ctx) })
		wg.Go(func() { a.runForge(ctx) })
		wg.Go(func() { a.serveOwn(ctx, "deliver listener", a.deliver, a.deliverServer) })
		wg.Go(func() { a.serveOwn(ctx, "projects feed listener", a.feed, a.feedServer) })
		_ = a.Leader.Run(ctx)
		wg.Wait()
	}()
}

// Stop ends the loops and gives the leadership up, and waits for both.
func (a *App) Stop() {
	a.mu.Lock()
	cancel, done := a.cancel, a.done
	a.cancel = nil
	a.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// Close stops the App and releases what it holds.
func (a *App) Close() {
	a.Stop()
	for i := len(a.closes) - 1; i >= 0; i-- {
		a.closes[i]()
	}
	a.closes = nil
}
