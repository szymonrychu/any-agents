package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/hooks"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/resources"
	"github.com/szymonrychu/any-agents/internal/schedules"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

const webhookStop = 10 * time.Second

func (a *App) clusterConfig(o Options) (*rest.Config, error) {
	if o.Kubernetes != nil {
		return o.Kubernetes, nil
	}
	if path := a.Config.Kubeconfig; path != "" {
		c, err := clientcmd.BuildConfigFromFlags("", path)
		if err != nil {
			return nil, fmt.Errorf("kubeconfig: %w", err)
		}
		return c, nil
	}
	c, err := rest.InClusterConfig()
	if err != nil {
		a.Log.Warn("without access to Kubernetes the settings, webhooks and schedules are unavailable", "err", kube.Safe(err.Error()))
		return nil, nil
	}
	return c, nil
}

func (a *App) composeKubernetes(o Options) error {
	var source webhook.Source = noHooks{}
	var sink webhook.Sink = noHooks{}
	rc, err := a.clusterConfig(o)
	if err != nil {
		return err
	}
	if rc != nil {
		if source, sink, err = a.composeCluster(rc); err != nil {
			return err
		}
	}
	if a.Config.Webhook.Listen == "" {
		return nil
	}
	h, err := webhook.NewHandler(webhook.Options{Hooks: source, Sink: sink, Log: a.Log})
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", a.Config.Webhook.Listen)
	if err != nil {
		return fmt.Errorf("webhook listener: %w", err)
	}
	a.OnClose(func() { _ = ln.Close() })
	a.webhooks, a.webhookServer = ln, webhook.NewServer(a.whenSynced(h), 0)
	return nil
}

func (a *App) composeCluster(rc *rest.Config) (webhook.Source, webhook.Sink, error) {
	dyn, err := dynamic.NewForConfig(rc)
	if err != nil {
		return nil, nil, fmt.Errorf("kubernetes: %w", err)
	}
	ns, agents, access := a.Config.Namespace, a.Config.AgentNamespace, kube.NewAccess(dyn, 0)
	a.Controllers, err = controllers.New(controllers.Options{Dyn: dyn, Namespace: ns, AgentNamespace: agents, Log: a.Log,
		Kinds: controllers.ServerKinds(), Leads: a.Leader.IsLeader})
	if err != nil {
		return nil, nil, err
	}
	spaces := []string{ns}
	if agents != ns {
		spaces = append(spaces, agents)
	}
	res, err := resources.New(resources.Options{Access: access, Pool: a.Pool, Namespaces: spaces, AgentNamespace: agents, Log: a.Log})
	if err != nil {
		return nil, nil, err
	}
	hk, err := hooks.New(hooks.Options{Pool: a.Pool, Queue: a.Queue, Access: access, Resources: res, Settings: a.Controllers, Namespace: ns,
		AgentNamespace: agents, PublicURL: a.Config.Webhook.PublicURL, Retention: a.Config.Retention.Deliveries, Log: a.Log})
	if err != nil {
		return nil, nil, err
	}
	a.Schedules, err = schedules.New(schedules.Options{Pool: a.Pool, Clock: a.Clock, Queue: a.Queue, Access: access, Resources: res,
		Settings: a.Controllers, Source: a.Controllers, Namespace: ns, AgentNamespace: agents, Log: a.Log})
	if err != nil {
		return nil, nil, err
	}
	a.Services.Resources, a.Services.Webhooks, a.Services.Schedules = res, hk, a.Schedules
	a.AddLoop(Loop{Name: "schedules", Run: func(ctx context.Context) error {
		if err := a.Controllers.WaitSynced(ctx); err != nil {
			return err
		}
		return a.Schedules.Run(ctx)
	}})
	return a.Controllers, hk.Sink(), nil
}

type noHooks struct{}

func (noHooks) Lookup(string) (webhook.Hook, bool) { return webhook.Hook{}, false }

func (noHooks) Store(context.Context, webhook.Delivery) error {
	return errors.New("no access to Kubernetes")
}

func (a *App) Synced() bool { return a.synced.Load() }

func (a *App) whenSynced(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/hooks/") && !a.Synced() {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"starting"}`))
			return
		}
		h.ServeHTTP(w, r)
	})
}

func (a *App) WebhookAddr() net.Addr { return a.webhooks.Addr() }

func (a *App) runCluster(ctx context.Context) {
	if a.Controllers == nil {
		return
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() {
		if a.Controllers.WaitSynced(ctx) == nil {
			a.synced.Store(true)
		}
	})
	wg.Go(func() { a.followPolicy(ctx) })
	if err := a.Controllers.Run(ctx); err != nil {
		a.Log.Error("controllers", "err", kube.Safe(err.Error()))
	}
}

func (a *App) runWebhooks(ctx context.Context) {
	if a.webhookServer == nil {
		return
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		if err := a.webhookServer.Serve(webhook.LimitListener(a.webhooks, webhook.DefaultMaxConnections)); ctx.Err() == nil {
			a.Log.Error("webhook listener", "err", err)
		}
	}()
	<-ctx.Done()
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), webhookStop)
	defer cancel()
	if err := a.webhookServer.Shutdown(stop); err != nil {
		_ = a.webhookServer.Close()
	}
	<-ended
}
