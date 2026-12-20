package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/szymonrychu/any-agents/internal/forgecalls"
	"github.com/szymonrychu/any-agents/internal/gatelink"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/httpapi"
)

const forgeStop = 5 * time.Second

// composeForge builds the operation that the tool proxy asks; it is off without ServiceAccounts, unless a test
// supplies the gate. Its listener is its own: the public one and the one of the agents never serve it.
func (a *App) composeForge(o Options, records *gitgate.Records) (*forgecalls.Service, error) {
	f := a.Config.Forge
	if len(f.ServiceAccounts) == 0 && o.ForgeGate == nil {
		return nil, nil
	}
	var gate forgecalls.Gate = &gatelink.Client{URL: a.Config.Gate.URL, Key: a.Config.Gate.Key.Plain()}
	if o.ForgeGate != nil {
		gate = o.ForgeGate(gate)
	}
	opts := forgecalls.Options{Pool: a.Pool, Clock: a.Clock, Gate: gate, Changes: records, ProjectOf: a.Projects.ProjectOf, ServiceAccounts: f.ServiceAccounts, Tools: f.Tools, Expire: f.Expire,
		Actors: a.Kagent.AgentResolver(a.Config.SignIn().Audience())}
	if len(f.ServiceAccounts) > 0 {
		rc, err := clusterConfig(a.Config.Kubeconfig, o)
		if err != nil {
			return nil, err
		}
		if rc == nil {
			return nil, fmt.Errorf("forge.service_accounts needs access to Kubernetes to review the tokens")
		}
		if opts.Reviewer, err = forgecalls.NewKubeReviewer(rc, forgecalls.Audience); err != nil {
			return nil, fmt.Errorf("kubernetes: %w", err)
		}
	}
	svc, err := forgecalls.New(opts)
	if err != nil {
		return nil, err
	}
	a.AddLoop(Loop{Name: "forge approvals", Run: svc.Run})
	if len(f.ServiceAccounts) > 0 {
		ln, err := net.Listen("tcp", f.Listen)
		if err != nil {
			return nil, fmt.Errorf("forge listener: %w", err)
		}
		a.OnClose(func() { _ = ln.Close() })
		a.forge, a.forgeServer = ln, httpapi.NewServer(svc.Handler())
	}
	return svc, nil
}

func (a *App) ForgeAddr() net.Addr { return a.forge.Addr() }

// Forge is the operation for the tool proxy, nil when it is off.
func (a *App) Forge() *forgecalls.Service { return a.forgeCalls }

func (a *App) runForge(ctx context.Context) {
	a.serveOwn(ctx, "forge listener", a.forge, a.forgeServer)
}

// serveOwn serves the listener of an operation until ctx ends; a nil server is an operation that is off.
func (a *App) serveOwn(ctx context.Context, name string, ln net.Listener, srv *http.Server) {
	if srv == nil {
		return
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		if err := srv.Serve(ln); ctx.Err() == nil && err != http.ErrServerClosed {
			a.Log.Error(name, "err", err)
		}
	}()
	<-ctx.Done()
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), forgeStop)
	defer cancel()
	if err := srv.Shutdown(stop); err != nil {
		_ = srv.Close()
	}
	<-ended
}
