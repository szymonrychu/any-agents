package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/hooks"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/lineage"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/plugins"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/resources"
	"github.com/szymonrychu/any-agents/internal/rooms"
	"github.com/szymonrychu/any-agents/internal/schedules"
	"github.com/szymonrychu/any-agents/internal/templateskills"
	"github.com/szymonrychu/any-agents/internal/toolcatalogue"
	"github.com/szymonrychu/any-agents/internal/upstream"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

const webhookStop = 10 * time.Second

func clusterConfig(path string, o Options) (*rest.Config, error) {
	c, err := loadConfig(path, o)
	if c != nil {
		c.QPS, c.Burst = 50, 100
	}
	return c, err
}

func loadConfig(path string, o Options) (*rest.Config, error) {
	if o.Kubernetes != nil {
		return o.Kubernetes, nil
	}
	if path != "" {
		c, err := clientcmd.BuildConfigFromFlags("", path)
		if err != nil {
			return nil, fmt.Errorf("kubeconfig: %w", err)
		}
		return c, nil
	}
	c, err := rest.InClusterConfig()
	if err != nil {
		o.Log.Warn("without access to Kubernetes the settings, webhooks and schedules are unavailable", "err", kube.Safe(err.Error()))
		return nil, nil
	}
	return c, nil
}

func (a *App) composeKubernetes(o Options) error {
	var source webhook.Source = noHooks{}
	var sink webhook.Sink = noHooks{}
	rc, err := clusterConfig(a.Config.Kubeconfig, o)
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
	a.webhooks, a.webhookServer = ln, webhook.NewServer(h, 0)
	return nil
}

func (a *App) composeCluster(rc *rest.Config) (webhook.Source, webhook.Sink, error) {
	dyn, err := dynamic.NewForConfig(rc)
	if err != nil {
		return nil, nil, fmt.Errorf("kubernetes: %w", err)
	}
	ns, agents, access := a.Config.Namespace, a.Config.AgentNamespace, kube.NewAccess(dyn, 0)
	a.Projects.SetInUse(projects.ClusterInUse(dyn, ns))
	a.Projects.SetAgentInUse(projects.ClusterAgentInUse(dyn, ns))
	a.Controllers, err = controllers.New(controllers.Options{Dyn: dyn, Namespace: ns, AgentNamespace: agents, Log: a.Log,
		Kinds: controllers.ServerKinds(), Channels: a.channelSync(), Leads: a.Leader.IsLeader, ProjectOf: a.Projects.ProjectOf, CanBindGlobal: a.Projects.CanBindGlobal, Repositories: a.Projects.AllRepositories})
	if err != nil {
		return nil, nil, err
	}
	spaces := []string{ns}
	if agents != ns {
		spaces = append(spaces, agents)
	}
	for _, d := range a.Config.SecretDiscoveryNamespaces {
		if !slices.Contains(spaces, d) {
			return nil, nil, fmt.Errorf("secret_discovery_namespaces: %q is not a namespace the console serves (%s)", d, strings.Join(spaces, ", "))
		}
	}
	res, err := resources.New(resources.Options{Access: access, Pool: a.Pool, Namespaces: spaces, AgentNamespace: agents,
		DiscoveryNamespaces: a.Config.SecretDiscoveryNamespaces, Log: a.Log})
	if err != nil {
		return nil, nil, err
	}
	hk, err := hooks.New(hooks.Options{Pool: a.Pool, Queue: a.Queue, Access: access, Resources: res, Settings: a.Controllers, Namespace: ns,
		AgentNamespace: agents, PublicURL: a.Config.Webhook.PublicURL, Retention: a.Config.Retention.Deliveries, ProjectOf: a.Projects.ProjectOf, CanWrite: a.Projects.CanWrite, CanBindGlobal: a.Projects.CanBindGlobal, Log: a.Log})
	if err != nil {
		return nil, nil, err
	}
	a.Schedules, err = schedules.New(schedules.Options{Pool: a.Pool, Clock: a.Clock, Queue: a.Queue, Access: access, Resources: res,
		Settings: a.Controllers, Source: a.Controllers, Namespace: ns, AgentNamespace: agents, ProjectOf: a.Projects.ProjectOf, CanWrite: a.Projects.CanWrite, CanBindGlobal: a.Projects.CanBindGlobal, Log: a.Log})
	if err != nil {
		return nil, nil, err
	}
	a.Services.Resources, a.Services.Webhooks, a.Services.Schedules = res, hk, a.Schedules
	a.Services.Plugins = plugins.New(plugins.Options{Pool: a.Pool, Clock: a.Clock, Scanner: &plugins.Scanner{}, Access: access, Namespaces: spaces})
	a.AddLoop(Loop{Name: "schedules", Run: func(ctx context.Context) error {
		if err := a.Controllers.WaitSynced(ctx); err != nil {
			return err
		}
		return a.Schedules.Run(ctx)
	}})
	if err := a.addTemplateSkills(access); err != nil {
		return nil, nil, err
	}
	catalogue := toolcatalogue.New(toolcatalogue.Options{Access: access, Namespace: a.Config.AgentNamespace, Operations: func() []*ops.Operation { return a.Registry.Operations() }})
	a.Services.ToolCatalogueOps = catalogue
	a.addToolSync(catalogue)
	if err := a.addSkillPins(dyn); err != nil {
		return nil, nil, err
	}
	return a.Controllers, hk.Sink(), nil
}

// channelSync is the static channels of MessageChannel objects; nil while message rooms are off, so the kind is not served.
func (a *App) channelSync() controllers.ChannelSync {
	m := a.Config.MessageRooms
	if !m.Enabled() {
		return nil
	}
	return &rooms.Static{Client: rooms.Client{URL: a.Config.Upstreams.Messages, HTTP: upstream.ServiceClient(context.Background(), m.TokenURL, m.ClientID, m.ClientSecret.Plain())},
		AgentNamespace: a.Config.AgentNamespace, Sessions: rooms.AliveSessions(a.Pool)}
}

func (a *App) addTemplateSkills(access *kube.Access) error {
	f := a.Config.SkillsFollower
	if f.RepositoryPrefix == "" {
		return nil
	}
	entries, err := a.Config.AgentMap()
	if err != nil {
		return err
	}
	reader := upstream.SkillsReader{URL: a.Config.Upstreams.Skills, Prefix: f.RepositoryPrefix, HTTP: upstream.ServiceClient(context.Background(), f.TokenURL, f.ClientID, f.ClientSecret.Plain()), Log: a.Log}
	a.Services.TemplateSkillsOps = templateskills.New(templateskills.Options{Access: access, Skills: reader, Namespace: a.Config.AgentNamespace, Prefix: f.RepositoryPrefix,
		Users: skillPinUsers(entries, a.Projects.ProjectOf),
		Project: func(ctx context.Context) (string, error) {
			return lineage.Project(ctx, a.Pool, a.Projects.ProjectOf, "")
		}})
	return nil
}

func (a *App) addSkillPins(dyn dynamic.Interface) error {
	f := a.Config.SkillsFollower
	if f.RepositoryPrefix == "" {
		return nil
	}
	entries, err := a.Config.AgentMap()
	if err != nil {
		return err
	}
	a.AddLoop(Loop{Name: "skill pins", Run: func(ctx context.Context) error {
		reader := upstream.SkillsReader{URL: a.Config.Upstreams.Skills, Prefix: f.RepositoryPrefix, HTTP: upstream.ServiceClient(ctx, f.TokenURL, f.ClientID, f.ClientSecret.Plain()), Log: a.Log}
		pins := controllers.NewSkillPins(controllers.SkillPinsOptions{Dyn: dyn, Namespace: a.Config.AgentNamespace, Prefix: f.RepositoryPrefix, Current: reader.Current, Closure: reader.Closure, Users: skillPinUsers(entries, a.Projects.ProjectOf), Log: a.Log})
		return every(ctx, f.Interval, func(ctx context.Context) error {
			if err := pins.Pass(ctx); err != nil && ctx.Err() == nil {
				a.Log.Warn("skill pins", "err", kube.Safe(err.Error()))
			}
			return nil
		})
	}})
	return nil
}

func (a *App) addToolSync(catalogue *toolcatalogue.Service) {
	f := a.Config.SkillsFollower
	if a.Config.Upstreams.Skills == "" || f.TokenURL == "" {
		return
	}
	a.AddLoop(Loop{Name: "tool sync", Run: func(ctx context.Context) error {
		reader := upstream.SkillsReader{URL: a.Config.Upstreams.Skills, HTTP: upstream.ServiceClient(ctx, f.TokenURL, f.ClientID, f.ClientSecret.Plain()), Log: a.Log}
		push := controllers.NewToolSync(controllers.ToolSyncOptions{Catalogue: catalogue.Build, Sync: reader.ToolSync, Log: a.Log})
		return every(ctx, a.Config.ToolsSync.Interval, func(ctx context.Context) error {
			if err := push.Pass(ctx); err != nil && ctx.Err() == nil {
				a.Log.Warn("tool sync pass", "err", kube.Safe(err.Error()))
			}
			return nil
		})
	}})
}

func skillPinUsers(entries map[string]config.AgentEntry, projectOf func(string) string) func(plural, key string) []string {
	return func(plural, key string) []string {
		if plural == "agents" {
			return []string{projectOf(key)}
		}
		var out []string
		for agent, e := range entries {
			if e.Template == key {
				out = append(out, projectOf(agent))
			}
		}
		return out
	}
}

type noHooks struct{}

var errNoCluster = errors.New("no access to Kubernetes")

func (noHooks) Lookup(string) (webhook.Hook, error) { return webhook.Hook{}, errNoCluster }

func (noHooks) Store(context.Context, webhook.Delivery) error { return errNoCluster }

func (noHooks) Ignore(context.Context, webhook.Ignored) error { return errNoCluster }

func (a *App) WebhookAddr() net.Addr { return a.webhooks.Addr() }

func (a *App) runCluster(ctx context.Context) {
	if a.Controllers == nil {
		return
	}
	var wg sync.WaitGroup
	defer wg.Wait()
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
