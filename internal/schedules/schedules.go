// Package schedules serves the schedules (contract.Schedules): the Schedule objects in
// Kubernetes, a preview of their fire times, run now and pause, and the loop that fires them.
//
// New(Options) returns the Service. Run(ctx) is the firing loop: every Interval (default 15 s)
// it calls Tick, which asks internal/schedule what is due for each Schedule of Source (the cache
// of the controllers) and queues the runs. It runs on every replica. A fire time is claimed by
// inserting the row of schedule_fires (unique per schedule and fire time) in the same
// transaction that queues the run, under an idempotency key of the schedule and the fire time,
// so two replicas fire a time once. Options: Pool and Clock (database time), Queue, Access
// (reads), Resources (writes, with the checks of a settings write), Settings (the priority of a
// RunPolicy), Source, Namespace (where Schedule objects live), AgentNamespace (where the Agents
// live), Interval and Log.
//
// The overlap rule Skip drops a fire time while a run of the schedule is still going; Queue puts
// the run into the group of the schedule, so it waits its turn behind the one that is going. The
// missed-run rule and the pause are those of internal/schedule.
package schedules

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/schedule"
	"github.com/szymonrychu/any-agents/internal/store"
)

const (
	kindID          = "schedules"
	previewCount    = 3
	defaultInterval = 15 * time.Second
	maxPauseRetries = 3
)

// Resources is what the service writes Schedule objects with: *resources.Service.
type Resources interface {
	ResourceApply(ctx context.Context, in contract.ResourceApplyIn) (contract.Resource, error)
	ResourceDelete(ctx context.Context, in contract.ResourceDeleteIn) (contract.Ack, error)
	PutSpec(ctx context.Context, kind, namespace, name string, spec map[string]any, version string) (contract.Resource, error)
}

// Settings gives the per-run settings of a RunPolicy: *controllers.Controllers.
type Settings interface {
	Settings(policy string) controllers.RunSettings
}

// Source lists the Schedules the loop fires: *controllers.Controllers.
type Source interface {
	Schedules() []v1alpha1.Schedule
}

// Options configures New.
type Options struct {
	Pool           *pgxpool.Pool
	Clock          *store.Clock
	Queue          *queue.Service
	Access         *kube.Access
	Resources      Resources
	Settings       Settings
	Source         Source
	Namespace      string
	AgentNamespace string
	ProjectOf      func(agent string) string
	CanWrite       func(agent, project string) bool
	CanBindGlobal  func(agent string) bool
	Interval       time.Duration
	Log            *slog.Logger
}

// Service implements contract.Schedules and runs the firing loop.
type Service struct {
	Options
}

var _ contract.Schedules = (*Service)(nil)

// New checks the options and returns the service.
func New(o Options) (*Service, error) {
	if o.Pool == nil || o.Queue == nil || o.Access == nil || o.Resources == nil || o.Settings == nil || o.Source == nil || o.Namespace == "" || o.AgentNamespace == "" {
		return nil, errors.New("schedules: Pool, Queue, Access, Resources, Settings, Source, Namespace and AgentNamespace are required")
	}
	if o.Interval <= 0 {
		o.Interval = defaultInterval
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{Options: o}, nil
}

func (s *Service) now(ctx context.Context) (time.Time, error) { return s.Clock.Now(ctx, s.Pool) }

func (s *Service) served(ctx context.Context) (kube.Served, error) {
	k, _ := kube.KindByID(kindID)
	srv, err := s.Access.Served(ctx, k)
	if err != nil {
		return kube.Served{}, kube.Translate(err)
	}
	return srv, nil
}

// ScheduleList lists the Schedule objects of the namespace.
func (s *Service) ScheduleList(ctx context.Context, in contract.ScheduleListIn) (ops.List[contract.Schedule], error) {
	out := ops.List[contract.Schedule]{Items: []contract.Schedule{}}
	srv, err := s.served(ctx)
	if err != nil {
		return out, err
	}
	list, err := s.Access.List(ctx, srv, s.Namespace, int64(in.Limit.Or(ops.DefaultLimit)), in.Cursor)
	if err != nil {
		return out, kube.Translate(err)
	}
	for i := range list.Items {
		if !s.inProject(&list.Items[i], in.ProjectID) {
			continue
		}
		v, err := s.view(ctx, &list.Items[i])
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, v)
	}
	out.NextCursor = list.GetContinue()
	return out, nil
}

func (s *Service) inProject(o *unstructured.Unstructured, project string) bool {
	if project == "" || s.ProjectOf == nil {
		return true
	}
	var sch v1alpha1.Schedule
	if runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, &sch) != nil {
		return false
	}
	own := s.ProjectOf(s.AgentNamespace + "/" + sch.Spec.Agent)
	if own == config.GlobalProject {
		return sch.Spec.Project == project
	}
	return own == project
}

func (s *Service) object(ctx context.Context, name string) (*unstructured.Unstructured, error) {
	srv, err := s.served(ctx)
	if err != nil {
		return nil, err
	}
	o, err := s.Access.Get(ctx, srv, s.Namespace, name)
	if err != nil {
		return nil, kube.Translate(err)
	}
	return o, nil
}

// ScheduleGet shows one Schedule object.
func (s *Service) ScheduleGet(ctx context.Context, in contract.ScheduleNameIn) (contract.Schedule, error) {
	o, err := s.object(ctx, in.Name)
	if err != nil {
		return contract.Schedule{}, err
	}
	return s.view(ctx, o)
}

// SchedulePut creates a Schedule or replaces its spec.
func (s *Service) SchedulePut(ctx context.Context, in contract.SchedulePutIn) (contract.Schedule, error) {
	res, err := s.Resources.PutSpec(ctx, kindID, s.Namespace, in.Name, in.Spec, in.Version)
	if err != nil {
		return contract.Schedule{}, err
	}
	return s.changed(ctx, res)
}

// ScheduleDelete deletes a Schedule object. The fire times it made stay in the log.
func (s *Service) ScheduleDelete(ctx context.Context, in contract.ScheduleDeleteIn) (contract.Ack, error) {
	ack, err := s.Resources.ResourceDelete(ctx, contract.ResourceDeleteIn{Kind: kindID, Namespace: s.Namespace, Name: in.Name, ResourceVersion: in.Version})
	if err != nil {
		return ack, err
	}
	kube.RecordEvent(ctx, s.Pool, s.Log, "schedule.updated", store.Subject{Kind: "schedule", ID: in.Name}, contract.Schedule{Name: in.Name})
	return ack, nil
}

// changed builds the view of a written object and records the event.
func (s *Service) changed(ctx context.Context, res contract.Resource) (contract.Schedule, error) {
	v, err := s.view(ctx, &unstructured.Unstructured{Object: res.Object})
	if err != nil {
		return contract.Schedule{}, err
	}
	kube.RecordEvent(ctx, s.Pool, s.Log, "schedule.updated", store.Subject{Kind: "schedule", ID: v.Name}, v)
	return v, nil
}

// ScheduleSetPaused sets spec.suspend. A write that meets a concurrent change reads again, up to a few times.
func (s *Service) ScheduleSetPaused(ctx context.Context, in contract.ScheduleSetPausedIn) (contract.Schedule, error) {
	for attempt := 1; ; attempt++ {
		o, err := s.object(ctx, in.Name)
		if err != nil {
			return contract.Schedule{}, err
		}
		spec, _, _ := unstructured.NestedMap(o.Object, "spec")
		spec["suspend"] = in.Paused
		res, err := s.Resources.PutSpec(ctx, kindID, s.Namespace, in.Name, spec, o.GetResourceVersion())
		var oe *ops.Error
		if errors.As(err, &oe) && oe.Code == ops.CodeConflict && attempt < maxPauseRetries {
			continue
		}
		if err != nil {
			return contract.Schedule{}, err
		}
		return s.changed(ctx, res)
	}
}

// ScheduleRun queues a run of the schedule now, whatever its pause and overlap rules say.
func (s *Service) ScheduleRun(ctx context.Context, in contract.ScheduleRunIn) (contract.Run, error) {
	o, err := s.object(ctx, in.Name)
	if err != nil {
		return contract.Run{}, err
	}
	sch, err := typed(o)
	if err != nil {
		return contract.Run{}, err
	}
	if err := s.checkProject(sch); err != nil {
		return contract.Run{}, err
	}
	actor := kube.ActorOf(ctx)
	var run queue.Run
	err = store.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		res, err := s.enqueue(ctx, tx, actor, sch, "", "run now by "+nameOf(actor))
		run = res.Run
		return err
	})
	if err != nil {
		return contract.Run{}, err
	}
	s.Queue.Notify(ctx)
	out := runView(run)
	if a, ok := ops.ActorFrom(ctx); ok {
		out.CreatedBy = a
	}
	return out, nil
}

func nameOf(a store.Actor) string {
	if a.Name != "" {
		return a.Name
	}
	return a.Subject
}

// SchedulePreview lists when a cron would fire.
func (s *Service) SchedulePreview(ctx context.Context, in contract.SchedulePreviewIn) (contract.SchedulePreview, error) {
	now, err := s.now(ctx)
	if err != nil {
		return contract.SchedulePreview{}, err
	}
	zone := in.TimeZone
	times, err := schedule.Preview(v1alpha1.ScheduleSpec{Schedule: in.Cron, TimeZone: &zone}, now, in.Count)
	if err != nil {
		return contract.SchedulePreview{}, ops.Invalid("%s", kube.Safe(err.Error()))
	}
	return contract.SchedulePreview{NextRuns: times}, nil
}

func typed(o *unstructured.Unstructured) (v1alpha1.Schedule, error) {
	var sch v1alpha1.Schedule
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, &sch); err != nil {
		return sch, ops.Invalid("the object is not a Schedule this console can read")
	}
	return sch, nil
}

func (s *Service) view(ctx context.Context, o *unstructured.Unstructured) (contract.Schedule, error) {
	sch, err := typed(o)
	if err != nil {
		return contract.Schedule{}, err
	}
	spec, _ := o.Object["spec"].(map[string]any)
	if spec == nil {
		spec = map[string]any{}
	}
	zone := "UTC"
	if sch.Spec.TimeZone != nil && *sch.Spec.TimeZone != "" {
		zone = *sch.Spec.TimeZone
	}
	out := contract.Schedule{
		Name: o.GetName(), Cron: sch.Spec.Schedule, TimeZone: zone, Paused: sch.Spec.Suspend != nil && *sch.Spec.Suspend,
		NextRuns: []time.Time{}, Spec: spec, Conditions: kube.Conditions(o), ManagedBy: kube.ManagedBy(o), Version: o.GetResourceVersion(),
	}
	now, err := s.now(ctx)
	if err != nil {
		return out, err
	}
	if next, err := schedule.Preview(sch.Spec, now, previewCount); err == nil {
		out.NextRuns = next
	}
	last, err := store.One[struct {
		ID        int64     `db:"id"`
		CreatedAt time.Time `db:"created_at"`
		State     string    `db:"state"`
	}](ctx, s.Pool, "SELECT id, created_at, state FROM runs WHERE source = 'schedule' AND source_ref = $1 ORDER BY id DESC LIMIT 1", o.GetName())
	switch {
	case err == nil:
		out.LastRun = &contract.ScheduleRun{RunID: strconv.FormatInt(last.ID, 10), At: last.CreatedAt, State: contract.RunState(last.State)}
	case !errors.Is(err, pgx.ErrNoRows):
		return out, err
	}
	return out, nil
}

func (s *Service) checkProject(sch v1alpha1.Schedule) error {
	return projects.CheckRunProject(s.ProjectOf, s.CanWrite, s.CanBindGlobal, s.AgentNamespace+"/"+sch.Spec.Agent, sch.Spec.Project)
}

// enqueue queues the run of a schedule in the transaction. key is the idempotency key, empty for a run now.
func (s *Service) enqueue(ctx context.Context, tx pgx.Tx, actor store.Actor, sch v1alpha1.Schedule, key, why string) (queue.EnqueueResult, error) {
	policy := ""
	if sch.Spec.PolicyRef != nil {
		policy = sch.Spec.PolicyRef.Name
	}
	settings := s.Settings.Settings(policy)
	return s.Queue.EnqueueTx(ctx, tx, actor, queue.EnqueueInput{
		IdempotencyKey: key, Title: sch.Name + " (schedule)", Agent: s.AgentNamespace + "/" + sch.Spec.Agent, Source: "schedule", SourceRef: sch.Name, ProjectID: sch.Spec.Project,
		// The group is what makes a run wait for the one that is going; a fire time is never held to
		// wait for more events, so the hold is none.
		GroupKey: "schedule/" + sch.Name, Hold: &queue.HoldPolicy{}, Prompt: sch.Spec.Prompt, Priority: settings.Priority,
		Event: &queue.EventRef{Kind: "schedule", Ref: sch.Name, Summary: why},
	})
}

// Run fires the schedules until ctx ends.
func (s *Service) Run(ctx context.Context) error {
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	for {
		if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			s.Log.Error("schedule tick", "err", kube.Safe(err.Error()))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// Tick judges every schedule of the source once at the time of the database.
func (s *Service) Tick(ctx context.Context) error {
	now, err := s.now(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, sch := range s.Source.Schedules() {
		if err := s.consider(ctx, sch, now); err != nil {
			errs = append(errs, fmt.Errorf("schedule %s: %w", sch.Name, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) consider(ctx context.Context, sch v1alpha1.Schedule, now time.Time) error {
	last := sch.CreationTimestamp.Time
	var fired *time.Time
	if err := s.Pool.QueryRow(ctx, "SELECT max(fire_time) FROM schedule_fires WHERE schedule = $1", sch.Name).Scan(&fired); err != nil {
		return err
	}
	if fired != nil && fired.After(last) {
		last = *fired
	}
	d, err := schedule.Due(sch.Spec, last, now)
	if err != nil || d.Advance.IsZero() {
		// A spec that does not validate is reported by its controller; there is nothing to fire.
		return nil
	}
	return s.fire(ctx, sch, d)
}

// fire claims the fire time and queues its run, in one transaction.
func (s *Service) fire(ctx context.Context, sch v1alpha1.Schedule, d schedule.Decision) error {
	outcome, why := "skipped", d.Reason
	var fire contract.Schedule
	err := store.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := store.Lock(ctx, tx, "schedule:"+sch.Name); err != nil {
			return err
		}
		run := d.Run
		if run && (sch.Spec.Overlap == nil || *sch.Spec.Overlap == v1alpha1.OverlapSkip) { // Skip is the default
			var active bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM runs WHERE source = 'schedule' AND source_ref = $1
				AND state NOT IN ('succeeded', 'failed', 'cancelled'))`, sch.Name).Scan(&active); err != nil {
				return err
			}
			if active {
				run, why = false, "a run of the schedule is still going: the overlap rule is Skip"
			}
		}
		if run {
			if err := s.checkProject(sch); err != nil {
				run, why = false, err.Error()
			}
		}
		if run {
			outcome = "fired"
			if d.CatchUp {
				outcome = "caught_up"
			}
		}
		var fireID int64
		err := tx.QueryRow(ctx, `INSERT INTO schedule_fires (schedule, fire_time, outcome, reason) VALUES ($1, $2, $3, $4)
			ON CONFLICT (schedule, fire_time) DO NOTHING RETURNING id`, sch.Name, d.Advance, outcome, why).Scan(&fireID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // another replica claimed this fire time
		}
		if err != nil {
			return err
		}
		fire = contract.Schedule{Name: sch.Name, Cron: sch.Spec.Schedule, NextRuns: []time.Time{}, Spec: map[string]any{}}
		if !run {
			s.Log.Info("schedule fire time not run", "schedule", sch.Name, "reason", why)
			return s.event(ctx, tx, fire)
		}
		if why == "" {
			why = "scheduled run"
		}
		key := "schedule/" + sch.Name + "/" + strconv.FormatInt(d.FireTime.Unix(), 10)
		res, err := s.enqueue(ctx, tx, store.Actor{Subject: "schedule:" + sch.Name, Name: sch.Name, Kind: "system", Via: "schedule"}, sch, key, why)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE schedule_fires SET run_id = $2 WHERE id = $1", fireID, res.Run.ID); err != nil {
			return err
		}
		fire.LastRun = &contract.ScheduleRun{RunID: strconv.FormatInt(res.Run.ID, 10), At: res.Run.CreatedAt, State: contract.RunState(res.Run.State)}
		return s.event(ctx, tx, fire)
	})
	if err != nil {
		return err
	}
	s.Queue.Notify(ctx)
	return nil
}

func (s *Service) event(ctx context.Context, tx pgx.Tx, v contract.Schedule) error {
	_, err := store.AppendEvent(ctx, tx, store.NewEvent{Type: "schedule.updated", Subject: store.Subject{Kind: "schedule", ID: v.Name}, Data: v})
	return err
}

// runView is the contract view of a queued run.
func runView(r queue.Run) contract.Run {
	ns, name, _ := strings.Cut(r.Agent, "/")
	out := contract.Run{
		ID: strconv.FormatInt(r.ID, 10), Title: r.Title, Agent: contract.AgentRef{Namespace: ns, Name: name}, Source: contract.RunSource(r.Source),
		SourceRef: r.SourceRef, State: contract.RunState(r.State), Priority: r.Priority, GroupKey: r.GroupKey, ProjectID: r.ProjectID, Prompt: r.Prompt,
		SessionID: r.SessionID, ParentSessionID: r.ParentSessionID, Attempt: r.Attempt, MaxAttempts: r.MaxAttempts,
		CreatedBy: contract.Actor{Subject: r.CreatedBy}, CreatedAt: r.CreatedAt, QueuedAt: r.QueuedAt, StartedAt: r.StartedAt,
		FinishedAt: r.FinishedAt, CancelRequestedAt: r.CancelRequestedAt, EventCount: r.EventCount,
	}
	if r.ParentRunID != nil {
		out.ParentRunID = strconv.FormatInt(*r.ParentRunID, 10)
	}
	if w := r.WaitReason; w != nil {
		out.WaitReason = &contract.WaitReason{Code: contract.WaitCode(w.Code), Message: w.Message, Since: w.Since, Until: w.Until}
	}
	if o := r.Outcome; o != nil {
		out.Outcome = &contract.Outcome{Code: o.Code, Message: o.Message, Cause: contract.Cause(o.Cause)}
	}
	return out
}
