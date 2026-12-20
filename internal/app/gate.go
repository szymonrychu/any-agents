package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/events"
	"github.com/szymonrychu/any-agents/internal/gatelink"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/store"
)

const (
	gatePoll   = 10 * time.Second
	gateSettle = 200 * time.Millisecond // many events at once are one look for work
	gateStop   = 5 * time.Second
	readyAfter = 3 * time.Second
)

// GateProcess is the process between the agents and the forges. It has no login of the owner in
// kagent: it only asks kagent whose token it got.
type GateProcess struct {
	pool        *pgxpool.Pool
	gate        *gitgate.Gate
	controllers *controllers.Controllers
	log         *slog.Logger
	key         string

	git, internal, metrics net.Listener
	closes                 []func()
}

func NewGate(ctx context.Context, cfg *config.Config, o Options) (_ *GateProcess, err error) {
	if err := cfg.RequireGate(); err != nil {
		return nil, err
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	g := &GateProcess{log: o.Log, key: cfg.Gate.Key.Plain()}
	defer func() {
		if err != nil {
			g.Close()
			err = errors.New(cfg.Scrub(err.Error()))
		}
	}()
	rc, err := clusterConfig(cfg.Kubeconfig, o)
	if err != nil {
		return nil, err
	}
	if rc == nil {
		return nil, errors.New("the gate needs access to Kubernetes: the Repository objects say who may use what")
	}
	dyn, err := dynamic.NewForConfig(rc)
	if err != nil {
		return nil, fmt.Errorf("kubernetes: %w", err)
	}
	declared, err := cfg.ProjectMap()
	if err != nil {
		return nil, err
	}
	_, agentProjects, err := projectMaps(cfg)
	if err != nil {
		return nil, err
	}
	projectOf := projects.New(projects.Options{Agents: agentProjects}).ProjectOf
	repos := map[string]config.ProjectRepositories{}
	for id, p := range declared {
		repos[id] = p.Repositories
	}
	if g.controllers, err = controllers.New(controllers.Options{Dyn: dyn, Namespace: cfg.Namespace, AgentNamespace: cfg.AgentNamespace, Log: o.Log, Kinds: controllers.GateKinds(), ProjectOf: projectOf, ProjectRepos: repos}); err != nil {
		return nil, err
	}
	kc, err := kagentConfig(cfg.Kagent)
	if err != nil {
		return nil, err
	}
	client, err := kagent.New(kc)
	if err != nil {
		return nil, fmt.Errorf("kagent: %w", err)
	}
	g.closes = append(g.closes, func() { _ = client.Close() })
	if g.pool, err = openDatabase(ctx, cfg); err != nil {
		return nil, err
	}
	g.closes = append(g.closes, g.pool.Close)
	if g.gate, err = gitgate.New(gitgate.Options{Pool: g.pool, Dir: cfg.Gate.Dir, CAFile: cfg.Gate.CA, Log: o.Log,
		Limits: gitgate.Limits{LFSObjectBytes: cfg.Gate.LFSObjectBytes, LFSPushBytes: cfg.Gate.LFSPushBytes, LFSRepoBytes: cfg.Gate.LFSRepoBytes}, Repositories: g.controllers, Secrets: g.controllers, ProjectOf: projectOf,
		Agents: gatelink.Agents{Resolver: client.AgentResolver(gatelink.Audience)}, Sessions: gatelink.Outbox{Pool: g.pool}}); err != nil {
		return nil, err
	}
	g.closes = append(g.closes, g.gate.Close)
	for _, l := range []struct {
		to   *net.Listener
		addr string
	}{{&g.git, cfg.Gate.Listen}, {&g.internal, cfg.Gate.InternalListen}, {&g.metrics, cfg.Metrics.Listen}} {
		if l.addr == "" {
			continue
		}
		ln, err := net.Listen("tcp", l.addr)
		if err != nil {
			return nil, err
		}
		*l.to = ln
		g.closes = append(g.closes, func() { _ = ln.Close() })
	}
	return g, nil
}

func (g *GateProcess) GitAddr() net.Addr      { return g.git.Addr() }
func (g *GateProcess) InternalAddr() net.Addr { return g.internal.Addr() }

// Run ends without an error only when ctx ends; every other end is one the process must not survive.
func (g *GateProcess) Run(ctx context.Context) error {
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := map[string]func(context.Context) error{
		"gate": g.gate.Run,
		"git":  func(ctx context.Context) error { return g.gate.Serve(ctx, g.git) },
		"internal": func(ctx context.Context) error {
			return serveUntil(ctx, g.internal, gatelink.Handler(g.key, g.gate, g.log))
		},
		"repositories": g.controllers.Run,
		"events":       g.followEvents,
	}
	if g.metrics != nil {
		jobs["metrics"] = func(ctx context.Context) error { return serveUntil(ctx, g.metrics, g.probes()) }
	}
	errs := make(chan error, len(jobs))
	var wg sync.WaitGroup
	for name, job := range jobs {
		wg.Go(func() {
			defer cancel()
			err := job(work)
			if errors.Is(err, context.Canceled) {
				err = nil
			}
			if err != nil {
				err = fmt.Errorf("%s: %s", name, kube.Safe(err.Error()))
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	var all error
	for err := range errs {
		all = errors.Join(all, err)
	}
	if all == nil && ctx.Err() == nil {
		return errors.New("a part of the gate ended by itself")
	}
	return all
}

func (g *GateProcess) followEvents(ctx context.Context) error {
	hub := events.NewHub(g.pool, gatePoll, store.EventsChannel)
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { hub.Run(ctx) })
	for ctx.Err() == nil {
		changed := hub.Changed()
		g.gate.Decided(contract.Approval{})
		hub.Wait(ctx, changed, gatePoll)
		sleep(ctx, gateSettle)
	}
	return nil
}

func (g *GateProcess) probes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_ = g.gate.WriteMetrics(w)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyAfter)
		defer cancel()
		if err := g.controllers.Ready(); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if store.Ready(ctx, g.pool) != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	})
	return mux
}

func (g *GateProcess) Close() {
	for i := len(g.closes) - 1; i >= 0; i-- {
		g.closes[i]()
	}
	g.closes = nil
}

func serveUntil(ctx context.Context, ln net.Listener, h http.Handler) error {
	srv, stopped := httpapi.NewServer(h), make(chan struct{})
	ended := context.AfterFunc(ctx, func() {
		defer close(stopped)
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), gateStop)
		defer cancel()
		if srv.Shutdown(stop) != nil {
			_ = srv.Close()
		}
	})
	err := srv.Serve(ln)
	if ended() {
		return err
	}
	<-stopped
	return nil
}
