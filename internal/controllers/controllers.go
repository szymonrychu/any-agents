// Package controllers keeps the status of the kinds the console owns (Webhook, Schedule,
// RunPolicy, Repository) up to date and holds the cache that the webhook handler and the queue
// read from. Options.Kinds picks which: the server runs ServerKinds, the gate process runs
// GateKinds.
//
// New(Options) returns Controllers; Run(ctx) starts one informer per kind in the own namespace
// and a worker per kind, and blocks until ctx ends. A worker writes the Ready condition and
// observedGeneration of an object, and writes only when they differ, so any number of replicas
// may run it. Options: Dyn (dynamic client), Namespace (the namespace of the service, the only
// one watched and the only one whose Secrets are read, by get), AgentNamespace (where the
// Agents live, to name them as namespace/name in the queue), Resync (default one minute; a Secret
// that appears later is noticed at the next resync) and Log.
//
// The cache answers Lookup (webhook.Source, for the webhook handler), Webhook, Schedules,
// RunPolicy, Settings (per run) and Policy (queue.Policy; PolicySource is its interface).
package controllers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/util/workqueue"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/kube"
)

const (
	firstSyncWarn = 30 * time.Second
	watchWarnGap  = time.Minute
)

// Options configures New.
type Options struct {
	Dyn            dynamic.Interface
	Namespace      string
	AgentNamespace string
	Resync         time.Duration
	Log            *slog.Logger
	// Kinds are the plurals this process keeps up to date: ServerKinds when empty. The server
	// never reads the Secrets of a Repository, which belong to the gate (GateKinds).
	Kinds []string
	// Leads stops the status writes of a replica that does not lead; nil writes always.
	Leads     func() bool
	ProjectOf func(agent string) string
	// CanBindGlobal says whether a global agent may have its runs bound to the project global.
	CanBindGlobal func(agent string) bool
	// Repositories lists the repositories of every project as they are now, console projects included.
	Repositories func() map[string]config.ProjectRepositories
	// Channels runs the messagechannels kind; without it the kind is not served.
	Channels ChannelSync
}

// ServerKinds are the kinds the server process runs.
func ServerKinds() []string { return []string{"webhooks", "schedules", "runpolicies"} }

// GateKinds are the kinds the gate process runs.
func GateKinds() []string { return []string{"repositories"} }

// Controllers is the set of the four controllers and their cache.
type Controllers struct {
	Options
	informers map[string]cache.SharedIndexInformer
	queues    map[string]workqueue.TypedRateLimitingInterface[string]
	factory   dynamicinformer.DynamicSharedInformerFactory
	secrets   *secretReader
	running   atomic.Bool
	warnMu    sync.Mutex
	warnedAt  map[string]time.Time
}

// New checks the options and builds the informers; Run starts them.
func New(o Options) (*Controllers, error) {
	if o.Dyn == nil || o.Namespace == "" || o.AgentNamespace == "" {
		return nil, errors.New("controllers: Dyn, Namespace and AgentNamespace are required")
	}
	if len(o.Kinds) == 0 {
		o.Kinds = ServerKinds()
	}
	if o.Channels != nil && !slices.Contains(o.Kinds, "messagechannels") {
		o.Kinds = append(slices.Clone(o.Kinds), "messagechannels")
	}
	if o.Resync <= 0 {
		o.Resync = time.Minute
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	c := &Controllers{Options: o, informers: map[string]cache.SharedIndexInformer{}, queues: map[string]workqueue.TypedRateLimitingInterface[string]{}, warnedAt: map[string]time.Time{},
		secrets: newSecretReader(o.Dyn, o.Namespace, min(30*time.Second, o.Resync/2))}
	factory := dynamicinformer.NewFilteredDynamicSharedInformerFactory(o.Dyn, o.Resync, o.Namespace, nil)
	for _, plural := range o.Kinds {
		inf := factory.ForResource(c.gvr(plural)).Informer()
		q := workqueue.NewTypedRateLimitingQueue(workqueue.DefaultTypedControllerRateLimiter[string]())
		c.informers[plural], c.queues[plural] = inf, q
		if err := inf.SetWatchErrorHandler(func(_ *cache.Reflector, err error) { c.warnWatch(plural, err) }); err != nil {
			return nil, err
		}
		enqueue := func(obj any) {
			if key, err := cache.MetaNamespaceKeyFunc(obj); err == nil {
				q.Add(key)
			}
		}
		if _, err := inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
			AddFunc: enqueue, UpdateFunc: func(_, n any) { enqueue(n) },
			DeleteFunc: func(any) { c.touchDependents(plural) },
		}); err != nil {
			return nil, err
		}
		if plural == "repositories" {
			// An object that appears, or changes its URL, changes what its twins are.
			if _, err := inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
				AddFunc: func(any) { c.touchDependents(plural) }, UpdateFunc: func(old, now any) {
					if generation(old) != generation(now) {
						c.touchDependents(plural)
					}
				},
			}); err != nil {
				return nil, err
			}
		}
		if plural == "runpolicies" {
			// A policy that appears or goes changes what the objects that name it are.
			if _, err := inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
				AddFunc: func(any) { c.touchDependents(plural) }, UpdateFunc: func(_, _ any) { c.touchDependents(plural) },
			}); err != nil {
				return nil, err
			}
		}
	}
	c.factory = factory
	return c, nil
}

func (c *Controllers) gvr(plural string) schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: v1alpha1.GroupVersion.Group, Version: v1alpha1.GroupVersion.Version, Resource: plural}
}

func generation(obj any) int64 {
	if o, ok := obj.(metav1.Object); ok {
		return o.GetGeneration()
	}
	return 0
}

// touchDependents queues the objects that read what changed.
func (c *Controllers) touchDependents(plural string) {
	dependents := map[string][]string{"runpolicies": {"webhooks", "schedules"}, "repositories": {"repositories"}}
	for _, dep := range dependents[plural] {
		for _, key := range c.informers[dep].GetStore().ListKeys() {
			c.queues[dep].Add(key)
		}
	}
}

// Run starts the informers and the workers and blocks until ctx ends.
func (c *Controllers) Run(ctx context.Context) error {
	if !c.running.CompareAndSwap(false, true) {
		return errors.New("controllers: Run was called twice")
	}
	c.factory.Start(ctx.Done())
	slow := time.AfterFunc(firstSyncWarn, func() {
		if err := c.Ready(); err != nil {
			c.Log.Warn("the first sync with the Kubernetes API is taking long", "reason", err.Error())
		}
	})
	defer slow.Stop()
	var wg sync.WaitGroup
	for _, plural := range c.Kinds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.work(ctx, plural)
		}()
	}
	<-ctx.Done()
	for _, q := range c.queues {
		q.ShutDown()
	}
	wg.Wait()
	return nil
}

// Ready is nil once every informer had its first sync, and stays nil after: a later outage of the API
// does not make the process unready.
func (c *Controllers) Ready() error {
	var waiting []string
	for _, plural := range c.Kinds {
		if !c.informers[plural].HasSynced() {
			waiting = append(waiting, plural)
		}
	}
	if len(waiting) > 0 {
		return fmt.Errorf("waiting for the first sync of %s with the Kubernetes API", strings.Join(waiting, ", "))
	}
	return nil
}

func (c *Controllers) warnWatch(plural string, err error) {
	c.warnMu.Lock()
	quiet := time.Since(c.warnedAt[plural]) < watchWarnGap
	if !quiet {
		c.warnedAt[plural] = time.Now()
	}
	c.warnMu.Unlock()
	if !quiet {
		c.Log.Warn("cannot list or watch", "kind", plural, "err", kube.Safe(err.Error()))
	}
}

// WaitSynced blocks until the caches hold what the cluster held when Run started.
func (c *Controllers) WaitSynced(ctx context.Context) error {
	for _, inf := range c.informers {
		if !cache.WaitForCacheSync(ctx.Done(), inf.HasSynced) {
			return fmt.Errorf("controllers: the caches did not sync: %w", ctx.Err())
		}
	}
	return nil
}

// object reads an object of the cache as the typed kind.
func object[T any](c *Controllers, plural, name string) (T, bool) {
	var zero T
	raw, exists, err := c.informers[plural].GetStore().GetByKey(c.Namespace + "/" + name)
	if err != nil || !exists {
		return zero, false
	}
	u, ok := raw.(*unstructured.Unstructured)
	if !ok {
		return zero, false
	}
	var out T
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return zero, false
	}
	return out, true
}

// all reads every object of a kind of the cache.
func all[T any](c *Controllers, plural string) []T {
	var out []T
	for _, raw := range c.informers[plural].GetStore().List() {
		u, ok := raw.(*unstructured.Unstructured)
		if !ok {
			continue
		}
		var t T
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &t); err == nil {
			out = append(out, t)
		}
	}
	return out
}
