package app

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/agenttools"
	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/asks"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/events"
	"github.com/szymonrychu/any-agents/internal/gatelink"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/reach"
	"github.com/szymonrychu/any-agents/internal/reports"
	"github.com/szymonrychu/any-agents/internal/rooms"
	"github.com/szymonrychu/any-agents/internal/runs"
	"github.com/szymonrychu/any-agents/internal/sessions"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/system"
	"github.com/szymonrychu/any-agents/internal/transcript"
	"github.com/szymonrychu/any-agents/internal/upstream"
)

const (
	// retentionEvery is how often rows past their retention are removed.
	retentionEvery = 10 * time.Minute
	// dispatchEvery is the longest the dispatcher waits for a wake-up before it looks again.
	dispatchEvery    = 2 * time.Second
	loginsKept       = 24 * time.Hour
	idleArchiveAfter = 24 * time.Hour
	messagesEvery    = 2 * time.Second
	backfillEvery    = 10 * time.Second
	reportsEvery     = 15 * time.Second
)

func kagentConfig(c config.Kagent) (kagent.Config, error) {
	cfg := kagent.Config{URL: c.URL}
	if ca := c.CA; ca != "" {
		pem, err := os.ReadFile(ca)
		if err != nil {
			return cfg, fmt.Errorf("kagent ca: %w", err)
		}
		cfg.RootCAs = x509.NewCertPool()
		if !cfg.RootCAs.AppendCertsFromPEM(pem) {
			return cfg, fmt.Errorf("kagent ca: %s holds no certificate", ca)
		}
	}
	return cfg, nil
}

// agentSetups turns the agents setting into what the capacity source needs.
func agentSetups(a *App) (map[kagent.AgentRef]kagent.AgentSetup, error) {
	entries, err := a.Config.AgentMap()
	if err != nil {
		return nil, err
	}
	out := map[kagent.AgentRef]kagent.AgentSetup{}
	for name, e := range entries {
		ref, err := kagent.ParseAgentRef(name)
		if err != nil {
			return nil, err
		}
		ns, tpl, _ := strings.Cut(e.Template, "/")
		out[ref] = kagent.AgentSetup{Template: kagent.TemplateRef{Atespace: ns, Name: tpl}, Pool: e.Pool}
	}
	return out, nil
}

func projectOptions(c *config.Config) (projects.Options, error) {
	declared, err := c.ProjectMap()
	if err != nil {
		return projects.Options{}, err
	}
	entries, err := c.AgentMap()
	if err != nil {
		return projects.Options{}, err
	}
	global, err := c.GlobalMap()
	if err != nil {
		return projects.Options{}, err
	}
	reserved, err := c.Reserved()
	if err != nil {
		return projects.Options{}, err
	}
	o := projects.Options{Reserved: reserved, Titles: map[string]string{}, Agents: map[string]string{}, Global: global, Repositories: map[string]config.ProjectRepositories{}}
	for id, p := range declared {
		o.Titles[id] = p.Title
		o.Repositories[id] = p.Repositories
	}
	for name, e := range entries {
		if _, isGlobal := global[name]; isGlobal {
			continue
		}
		if e.Project == "" {
			o.Unpinned = append(o.Unpinned, name)
		} else {
			o.Agents[name] = e.Project
		}
	}
	slices.Sort(o.Unpinned)
	if o.Reads, err = c.AgentReadMap(); err != nil {
		return projects.Options{}, err
	}
	if o.Starts, err = c.AgentStartMap(); err != nil {
		return projects.Options{}, err
	}
	return o, nil
}

// compose plugs the area packages into Services and collects their loops.
func (a *App) compose(_ context.Context, o Options) error {
	policy, err := a.Config.QueuePolicy()
	if err != nil {
		return err
	}
	a.Clock = &store.Clock{}
	a.Queue, err = queue.New(a.Pool, a.Clock, policy, transcript.Mask)
	if err != nil {
		return err
	}
	projectOpts, err := projectOptions(a.Config)
	if err != nil {
		return err
	}
	projectOpts.Store = projects.NewStore(a.Pool, nil)
	a.Projects = projects.New(projectOpts)
	a.Services.Projects = a.Projects
	a.Queue.SetProjectOf(a.Projects.ProjectOf)
	a.Queue.SetUnpinned(a.Projects.Unpinned)
	a.Queue.SetDeclared(func(id string) bool { _, ok := projectOpts.Titles[id]; return ok })
	a.AddLoop(Loop{Name: "project backfill", Run: func(ctx context.Context) error {
		return every(ctx, backfillEvery, func(ctx context.Context) error {
			_, err := a.Projects.Backfill(ctx, a.Pool)
			return err
		})
	}})
	kc, err := kagentConfig(a.Config.Kagent)
	if err != nil {
		return err
	}
	kc.OwnerIssuer, kc.OwnerSubject = a.Config.Owner.Issuer, a.Config.Owner.Subject
	if a.Kagent, err = kagent.New(kc); err != nil {
		return fmt.Errorf("kagent: %w", err)
	}
	a.OnClose(func() { _ = a.Kagent.Close() })
	setups, err := agentSetups(a)
	if err != nil {
		return err
	}
	a.Capacity = kagent.NewCapacitySource(a.Kagent, setups)
	a.Hub = events.NewHub(a.Pool, 0, store.EventsChannel, queue.NotifyChannel, sessions.Channel)

	starts, err := a.Config.AgentStartMap()
	if err != nil {
		return err
	}
	reads, err := a.Config.AgentReadMap()
	if err != nil {
		return err
	}
	prices, err := a.Config.PriceMap()
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for ref := range setups {
		known[ref.Namespace+"/"+ref.Name] = true
	}
	a.Runs = runs.New(runs.Options{Queue: a.Queue, Pool: a.Pool, Clock: a.Clock, Mask: transcript.Mask, Slots: a.poolSlots,
		Agents: known, Starts: starts, StartsDepth: a.Config.AgentStartsDepth, Reads: reads, ProjectOf: a.Projects.ProjectOf, CanWrite: a.Projects.CanWrite, CanBindGlobal: a.Projects.CanBindGlobal, CrossRead: a.Projects.CrossRead, Fanout: a.Config.AgentFanout, Rooms: a.Config.MessageRooms.Enabled()})
	a.Services.Runs, a.Services.Queue = a.Runs, a.Runs

	agents := make([]kagent.AgentRef, 0, len(setups))
	for ref := range setups {
		agents = append(agents, ref)
	}
	a.Reach = reach.New(reach.Options{Pool: a.Pool, Clock: a.Clock, Every: a.Config.Limits.Poll, Mark: a.Queue.KagentReach,
		Probe: func(ctx context.Context) error { return a.Kagent.Probe(ctx, agents) }})
	a.AddLoop(Loop{Name: "reach", Run: a.Reach.Run})
	a.Sessions = sessions.New(sessions.Options{Pool: a.Pool, Queue: a.Queue, Kagent: a.Kagent, Capacity: a.Capacity, Hub: a.Hub, Reach: a.Reach,
		Clock: a.Clock, Mask: transcript.Mask, Poll: a.Config.Limits.Poll, Reads: reads, ProjectOf: a.Projects.ProjectOf, Binding: a.Projects.Binding, CanWrite: a.Projects.CanWrite, CrossRead: a.Projects.CrossRead, TranscriptRetention: a.Config.Retention.Transcripts,
		WakeAgents: a.Config.Deliver.WakeAgents, RecentWithin: a.Config.Deliver.RecentWithin, WakeSpawnsPerHour: a.Config.Deliver.WakeSpawnsPerHour,
		WakesPerGroupPerHour: a.Config.Deliver.WakesPerGroupPerHour, WakesPerTenantPerHour: a.Config.Deliver.WakesPerTenantPerHour})
	a.Services.Sessions, a.Services.Agents = a.Sessions, a.Sessions
	a.addMessageRooms()
	a.addRunReports()
	a.AgentTools = agenttools.New(agenttools.Options{Pool: a.Pool, Operations: func() []*ops.Operation { return a.Registry.Operations() }, Log: a.Log})
	a.Services.AgentToolSettings = a.AgentTools
	a.Events = events.NewLog(events.Options{Pool: a.Pool, Hub: a.Hub, Rewrite: a.Runs.Rewrite, Sessions: a.Sessions, ProjectOf: a.Projects.ProjectOf, AgentNamespace: a.Config.AgentNamespace})

	up, views := a.Config.Upstreams, a.Config.UpstreamViews
	if up != (config.Upstreams{}) {
		if a.Upstream, err = upstream.New(upstream.Options{Services: map[string]string{"rag": up.RAG, "sdd": up.SDD, "skills": up.Skills, "messages": up.Messages},
			Views:     map[string]string{"rag": views.RAG, "sdd": views.SDD, "skills": views.Skills, "messages": views.Messages},
			PublicURL: a.Config.PublicURL, Issuer: a.Config.Auth.Issuer, Log: a.Log}); err != nil {
			return err
		}
	}
	var upstreamHealth func(context.Context) []contract.Health
	if a.Upstream != nil {
		upstreamHealth = a.Upstream.Health
	}

	a.Services.System = system.New(system.Options{Pool: a.Pool, Queue: a.Queue, Runs: a.Runs, Kagent: a.Kagent, Capacity: a.Capacity, Events: a.Events,
		Mask: transcript.Mask, Clock: a.Clock, Alerts: a.Config.Matrix.URL != "", Configured: a.Config.Upstreams, Operations: func() []*ops.Operation { return a.Registry.Operations() },
		Leader: func(ctx context.Context) (bool, error) { return LeaderHeld(ctx, a.Pool), nil }, Upstreams: upstreamHealth, Prices: prices, ProjectOf: a.Projects.ProjectOf,
		SessionProject: func(ctx context.Context, id string) (string, error) {
			_, project, err := a.Sessions.SessionScope(ctx, id)
			if e, _ := ops.FromError(err); e != nil && e.Code == ops.CodeNotFound {
				var runProject *string
				if qerr := a.Pool.QueryRow(ctx, "SELECT project_id FROM runs WHERE session_id = $1 ORDER BY id DESC LIMIT 1", id).Scan(&runProject); qerr == nil && runProject != nil {
					return *runProject, nil
				}
			}
			return project, err
		}})

	changes := gatelink.Changes{Records: gitgate.NewRecords(a.Pool, a.Clock)}
	if g := a.Config.Gate; g.URL != "" {
		changes.Gate = &gatelink.Client{URL: g.URL, Key: g.Key.Plain()}
	}
	a.Services.Changes = changes
	waiting := asks.New(asks.Options{Pool: a.Pool, Kagent: a.Kagent, Rows: askRows{a.Clock}, Every: a.Config.Limits.Poll, Log: a.Log})
	deciders := map[contract.ApprovalKind]approval.Decider{contract.ApprovalPush: changes.Records, contract.ApprovalTool: waiting, contract.ApprovalQuestion: waiting}
	if a.forgeCalls, err = a.composeForge(o, changes.Records); err != nil {
		return err
	}
	if a.forgeCalls != nil {
		deciders[contract.ApprovalForge] = a.forgeCalls
	}
	if err := a.composeDeliver(o); err != nil {
		return err
	}
	if err := a.composeProjectsFeed(o); err != nil {
		return err
	}
	a.Services.Approvals = approval.New(approval.Options{Pool: a.Pool, Clock: a.Clock, Deciders: deciders})
	a.AddLoop(Loop{Name: "asks", Run: waiting.Run})

	if err := a.composeKubernetes(o); err != nil {
		return err
	}
	if err := a.composeMatrix(); err != nil {
		return err
	}

	dispatcher := queue.NewDispatcher(a.Queue, a.Capacity, carefulStarter{inner: kagent.NewStarter(a.Kagent), pool: a.Pool, reach: a.Reach, sink: a.reportSink}, o.Dispatcher...)
	a.AddLoop(Loop{Name: "dispatcher", Run: func(ctx context.Context) error {
		for {
			changed := a.Hub.Changed()
			_, stepErr := dispatcher.Step(ctx)
			beatErr := store.Beat(ctx, a.Pool, "dispatcher", a.Leader.id)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if stepErr != nil || beatErr != nil {
				slog.Error("dispatcher", "step", transcript.Mask(fmt.Sprint(stepErr)), "beat", beatErr)
			}
			a.Hub.Wait(ctx, changed, dispatchEvery)
		}
	}})
	watcher := a.Sessions.NewWatcher()
	a.AddLoop(Loop{Name: "watcher", Run: watcher.Run})
	a.AddLoop(Loop{Name: "gate messages", Run: func(ctx context.Context) error {
		return every(ctx, messagesEvery, func(ctx context.Context) error { return gatelink.Deliver(ctx, a.Pool, a.Sessions.SessionSend, a.Log) })
	}})
	a.AddLoop(Loop{Name: "retention", Run: func(ctx context.Context) error {
		return every(ctx, retentionEvery, func(ctx context.Context) error {
			if _, err := a.Runs.Purge(ctx, a.Config.StoreRetention()); err != nil {
				return err
			}
			if n, err := a.Sessions.ArchiveIdle(ctx, idleArchiveAfter); err != nil {
				a.Log.Error("archive idle sessions", "err", err)
			} else if n > 0 {
				a.Log.Info("archived idle sessions", "count", n)
			}
			if err := store.NewLogins(a.Pool).Purge(ctx, time.Now().Add(-loginsKept)); err != nil {
				return err
			}
			return gatelink.PurgeMessages(ctx, a.Pool)
		})
	}})
	return nil
}

func (a *App) addMessageRooms() {
	m := a.Config.MessageRooms
	if !m.Enabled() {
		return
	}
	a.AddLoop(Loop{Name: "message rooms", Run: func(ctx context.Context) error {
		rec := &rooms.Reconciler{Pool: a.Pool, Client: rooms.Client{URL: a.Config.Upstreams.Messages, HTTP: upstream.ServiceClient(ctx, m.TokenURL, m.ClientID, m.ClientSecret.Plain())},
			Scope: a.Sessions.SessionScope, Trigger: m.Trigger, Log: a.Log}
		return every(ctx, m.Interval, func(ctx context.Context) error {
			if err := rec.Pass(ctx); err != nil && ctx.Err() == nil {
				a.Log.Warn("message rooms", "err", transcript.Mask(err.Error()))
			}
			return nil
		})
	}})
}

func (a *App) addRunReports() {
	loop := &reports.Loop{Pool: a.Pool, Send: a.Sessions.SessionSend, Scope: a.Sessions.SessionScope}
	if m := a.Config.MessageRooms; m.Enabled() {
		loop.Sink = a.reportSink
		client := rooms.Client{URL: a.Config.Upstreams.Messages, HTTP: upstream.ServiceClient(context.Background(), m.TokenURL, m.ClientID, m.ClientSecret.Plain())}
		loop.Post = func(ctx context.Context, tenant, channel, body, key string) error {
			if out, text := client.Post(ctx, tenant, channel, body, key); out != rooms.Done {
				return errors.New(text)
			}
			return nil
		}
	}
	a.AddLoop(Loop{Name: "run reports", Run: func(ctx context.Context) error {
		return every(ctx, reportsEvery, func(ctx context.Context) error {
			if err := loop.Pass(ctx); err != nil && ctx.Err() == nil {
				a.Log.Warn("run reports", "err", transcript.Mask(err.Error()))
			}
			return nil
		})
	}})
}

// reportSink is the report channel of a project, from the MessageChannel objects; none while there is no cluster.
func (a *App) reportSink(project string) (tenant, channel string, memberAgents []string, open, ok bool) {
	if a.Controllers == nil {
		return "", "", nil, false, false
	}
	return a.Controllers.ReportSink(project)
}

// poolSlots is the slot use per worker pool for the queue state. A pool is shown by the agent that
// fits most sessions in it.
func (a *App) poolSlots(ctx context.Context) ([]contract.PoolSlots, error) {
	pools, err := a.Capacity.Pools(ctx)
	if err != nil {
		return nil, err
	}
	held, err := a.Queue.HeldSlots(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]contract.PoolSlots, 0, len(pools))
	for _, p := range pools {
		ps := contract.PoolSlots{Namespace: p.Namespace, Name: p.Name}
		for _, ag := range p.Agents {
			if int(ag.Total) > ps.SlotsTotal {
				ps.SlotsTotal, ps.SlotsUsed = int(ag.Total), int(ag.Used)
			}
		}
		ps.SlotsUsed, ps.Note = queue.PoolPlaces(ps.SlotsTotal, ps.SlotsUsed, held[p.Namespace+"/"+p.Name])
		out = append(out, ps)
	}
	return out, nil
}

// every runs f now and then after each pause, until ctx ends; the first error ends it.
func every(ctx context.Context, pause time.Duration, f func(context.Context) error) error {
	for {
		if err := f(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
	}
}

// carefulStarter checks the epoch of the term just before a call that changes kagent, so that a
// replica that has just lost the lead does not start or stop anything, and tells a call that failed
// because kagent is out of reach from one that kagent answered.
type carefulStarter struct {
	inner queue.Starter
	pool  *pgxpool.Pool
	reach *reach.Record
	sink  func(project string) (tenant, channel string, memberAgents []string, open, ok bool)
}

func (c carefulStarter) Start(ctx context.Context, r queue.Run, messageID string) (queue.Started, error) {
	if err := store.CheckEpoch(ctx, c.pool); err != nil {
		return queue.Started{}, fmt.Errorf("%w: %w", queue.ErrUnreachable, err) // kagent was not asked
	}
	if err := recordStart(ctx, c.pool, r, messageID); err != nil {
		return queue.Started{}, err
	}
	if r.ContinueSessionID == "" {
		room, err := rooms.RoomOfRun(ctx, c.pool, r.ID)
		if err != nil {
			return queue.Started{}, fmt.Errorf("%w: %w", queue.ErrUnreachable, err)
		}
		if room == "" {
			r.Prompt += c.sinkLine(r)
		}
		if room != "" {
			r.Prompt += "\n\nYou share the any-messages room " + room + " with the session that started you and its other children. Post there with message_post when you are blocked, waiting on the owner, or hit an error you cannot fix; any-agents reports your finish."
		}
	}
	st, err := c.inner.Start(ctx, r, messageID)
	if errors.Is(err, queue.ErrUnclear) || errors.Is(err, queue.ErrStartInvalid) {
		err = c.judge(ctx, err)
	}
	return st, err
}

// sinkLine tells a run that has no room where to post when the project has an open report channel, which is
// not the channel of the agent itself.
func (c carefulStarter) sinkLine(r queue.Run) string {
	project := r.ProjectID
	if project == "" {
		project = "default"
	}
	tenant, channel, members, open, ok := c.sink(project)
	if !ok || !open || tenant != project || slices.Contains(members, r.Agent) {
		return ""
	}
	return "\n\nYou have no room; post blockers, owner waits and errors you cannot fix with message_post to channel " + channel + "; the platform reports your finish."
}

func (c carefulStarter) Stop(ctx context.Context, r queue.Run, session string) error {
	if err := store.CheckEpoch(ctx, c.pool); err != nil {
		return fmt.Errorf("%w: %w", queue.ErrUnreachable, err)
	}
	return c.judge(ctx, c.inner.Stop(ctx, r, session))
}

// judge marks an error as unreachable when kagent answers nobody; a start that was called invalid
// then is no longer invalid, so its error is kept as text only. The time of the call itself can be
// used up by now; a context that was cancelled means that this process stops, which is no answer either.
func (c carefulStarter) judge(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(ctx.Err(), context.Canceled) || c.reach.Outage(context.WithoutCancel(ctx)) {
		if errors.Is(err, queue.ErrStartInvalid) {
			return fmt.Errorf("%w: %v", queue.ErrUnreachable, err)
		}
		return fmt.Errorf("%w: %w", queue.ErrUnreachable, err)
	}
	return err
}
