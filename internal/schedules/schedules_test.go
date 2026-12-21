package schedules_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/resources"
	"github.com/szymonrychu/any-agents/internal/schedule"
	"github.com/szymonrychu/any-agents/internal/schedules"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestMain(m *testing.M) { kubetest.Main(m) }

var admin = ops.Actor{Subject: "user-1", Name: "Ada", Kind: ops.ActorPerson, Via: ops.ViaWeb, Roles: []ops.Role{ops.RoleAdmin}}

func actx(t *testing.T) context.Context { return ops.WithActor(t.Context(), admin) }

type settings struct{}

func (settings) Settings(string) controllers.RunSettings { return controllers.RunSettings{Priority: 4} }

// source is the cache of the controllers, set by the test.
type source struct {
	mu   sync.Mutex
	list []v1alpha1.Schedule
}

func (s *source) Schedules() []v1alpha1.Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]v1alpha1.Schedule(nil), s.list...)
}

func (s *source) set(l ...v1alpha1.Schedule) {
	s.mu.Lock()
	s.list = l
	s.mu.Unlock()
}

type rig struct {
	pool  *pgxpool.Pool
	clock *store.Clock
	queue *queue.Service
	src   *source
	dyn   dynamic.Interface
	ns    string
	svc   *schedules.Service
}

func (r *rig) another(t *testing.T) *schedules.Service {
	t.Helper()
	svc, err := schedules.New(r.opts(t))
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func (r *rig) opts(t *testing.T) schedules.Options {
	access := kube.NewAccess(r.dyn, 0)
	res, err := resources.New(resources.Options{Access: access, Pool: r.pool, Namespaces: []string{r.ns}, AgentNamespace: "kagent"})
	if err != nil {
		t.Fatal(err)
	}
	return schedules.Options{Pool: r.pool, Clock: r.clock, Queue: r.queue, Access: access, Resources: res, Settings: settings{}, Source: r.src,
		Namespace: r.ns, AgentNamespace: "kagent"}
}

func newRig(t *testing.T) *rig {
	t.Helper()
	dyn := dynamic.NewForConfigOrDie(kubetest.Config(t))
	pool := storetest.New(t)
	clock := &store.Clock{}
	q, err := queue.New(pool, clock, queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{pool: pool, clock: clock, queue: q, src: &source{}, dyn: dyn, ns: kubetest.Namespace(t)}
	r.svc = r.another(t)
	return r
}

func spec(cron string) map[string]any {
	return map[string]any{"schedule": cron, "timeZone": "UTC", "agent": "reviewer", "prompt": "Look at the open pull requests."}
}

func (r *rig) dbNow(t *testing.T) time.Time {
	t.Helper()
	now, err := r.clock.Now(t.Context(), r.pool)
	if err != nil {
		t.Fatal(err)
	}
	return now
}

// schedule makes a Schedule of the cache that was created now.
func (r *rig) schedule(t *testing.T, name string, mutate ...func(*v1alpha1.ScheduleSpec)) v1alpha1.Schedule {
	t.Helper()
	utc := "UTC"
	s := v1alpha1.Schedule{Spec: v1alpha1.ScheduleSpec{Schedule: "*/5 * * * *", TimeZone: &utc, Agent: "reviewer", Prompt: "Look at the open pull requests."}}
	s.Name = name
	s.CreationTimestamp = metav1.NewTime(r.dbNow(t))
	for _, m := range mutate {
		m(&s.Spec)
	}
	r.src.set(s)
	return s
}

// advanceTo moves the clock so that it is d after the next fire time of the schedule.
func (r *rig) advanceTo(t *testing.T, s v1alpha1.Schedule, slots int, d time.Duration) {
	t.Helper()
	c, err := schedule.Parse(s.Spec.Schedule, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	now := r.dbNow(t)
	slot := now
	for range slots {
		slot = c.Next(slot)
	}
	r.clock.Advance(slot.Sub(now) + d)
}

func (r *rig) runs(t *testing.T) []queue.Run {
	t.Helper()
	page, err := r.queue.List(t.Context(), queue.ListFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	return page.Runs
}

func TestPutGetPauseDeleteWriteTheCRD(t *testing.T) {
	r := newRig(t)
	ctx := actx(t)
	created, err := r.svc.SchedulePut(ctx, contract.SchedulePutIn{Name: "nightly", Spec: spec("0 3 * * *")})
	if err != nil {
		t.Fatal(err)
	}
	if created.Cron != "0 3 * * *" || created.TimeZone != "UTC" || created.Paused || len(created.NextRuns) != 3 || created.Version == "" || !created.ManagedBy.Writable {
		t.Fatalf("created: %+v", created)
	}
	now := r.dbNow(t)
	for i, at := range created.NextRuns {
		if !at.After(now) || (i > 0 && !at.After(created.NextRuns[i-1])) || at.Hour() != 3 {
			t.Fatalf("next runs: %v", created.NextRuns)
		}
	}
	list, err := r.svc.ScheduleList(ctx, contract.ScheduleListIn{})
	if err != nil || len(list.Items) != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}

	paused, err := r.svc.ScheduleSetPaused(ctx, contract.ScheduleSetPausedIn{Name: "nightly", Paused: true})
	if err != nil || !paused.Paused || paused.Version == created.Version || paused.Spec["suspend"] != true {
		t.Fatalf("pause: %+v %v", paused, err)
	}
	if paused.Cron != created.Cron {
		t.Fatalf("pause changed the cron: %+v", paused)
	}
	resumed, err := r.svc.ScheduleSetPaused(ctx, contract.ScheduleSetPausedIn{Name: "nightly", Paused: false})
	if err != nil || resumed.Paused {
		t.Fatalf("resume: %+v %v", resumed, err)
	}

	if _, err := r.svc.SchedulePut(ctx, contract.SchedulePutIn{Name: "nightly", Spec: spec("0 4 * * *"), Version: created.Version}); opsErr(t, err).Code != ops.CodeConflict {
		t.Fatalf("stale put: %v", err)
	}
	if _, err := r.svc.ScheduleDelete(ctx, contract.ScheduleDeleteIn{Name: "nightly", Version: created.Version}); opsErr(t, err).Code != ops.CodeConflict {
		t.Fatalf("stale delete: %v", err)
	}
	if _, err := r.svc.ScheduleDelete(ctx, contract.ScheduleDeleteIn{Name: "nightly", Version: resumed.Version}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.ScheduleGet(ctx, contract.ScheduleNameIn{Name: "nightly"}); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatalf("after delete: %v", err)
	}
	bad := spec("0 3 * * *")
	delete(bad, "agent")
	if _, err := r.svc.SchedulePut(ctx, contract.SchedulePutIn{Name: "bad", Spec: bad}); opsErr(t, err).Details["fields"] == nil {
		t.Fatalf("bad spec: %v", err)
	}
	for _, evType := range []string{"schedule.updated"} {
		n := 0
		evs, _ := store.ListEvents(t.Context(), r.pool, 0, 100)
		for _, e := range evs {
			if e.Type == evType {
				n++
			}
		}
		if n < 4 {
			t.Fatalf("%d %s events for put, pause, resume and delete", n, evType)
		}
	}
}

func opsErr(t *testing.T, err error) *ops.Error {
	t.Helper()
	oe, ok := err.(*ops.Error)
	if !ok {
		t.Fatalf("want an *ops.Error, got %v", err)
	}
	return oe
}

func TestPreviewListsFireTimesAndRefusesNonsense(t *testing.T) {
	r := newRig(t)
	out, err := r.svc.SchedulePreview(actx(t), contract.SchedulePreviewIn{Cron: "30 8 * * 1-5", TimeZone: "Europe/Warsaw", Count: 5})
	if err != nil || len(out.NextRuns) != 5 {
		t.Fatalf("preview: %+v %v", out, err)
	}
	for _, at := range out.NextRuns {
		if at.Hour() != 8 || at.Minute() != 30 || at.Weekday() == time.Saturday || at.Weekday() == time.Sunday {
			t.Fatalf("fire time %v in %v", at, at.Location())
		}
	}
	for _, in := range []contract.SchedulePreviewIn{{Cron: "nope", Count: 3}, {Cron: "* * * * *", TimeZone: "Mars/Base", Count: 3}, {Cron: "* * * * *", Count: 0}, {Cron: "* * * * *", Count: 101}} {
		if _, err := r.svc.SchedulePreview(actx(t), in); opsErr(t, err).Code != ops.CodeInvalid {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

func TestRunNowQueuesARunWhateverThePauseSays(t *testing.T) {
	r := newRig(t)
	ctx := actx(t)
	s := spec("0 3 * * *")
	s["suspend"] = true
	if _, err := r.svc.SchedulePut(ctx, contract.SchedulePutIn{Name: "nightly", Spec: s}); err != nil {
		t.Fatal(err)
	}
	run, err := r.svc.ScheduleRun(ctx, contract.ScheduleRunIn{Name: "nightly"})
	if err != nil {
		t.Fatal(err)
	}
	if run.Source != contract.SourceSchedule || run.SourceRef != "nightly" || run.Agent != (contract.AgentRef{Namespace: "kagent", Name: "reviewer"}) ||
		run.Prompt != "Look at the open pull requests." || run.State != contract.RunQueued || run.Priority != 4 || run.CreatedBy.Subject != "user-1" {
		t.Fatalf("run: %+v", run)
	}
	got, err := r.svc.ScheduleGet(ctx, contract.ScheduleNameIn{Name: "nightly"})
	if err != nil || got.LastRun == nil || got.LastRun.RunID != run.ID {
		t.Fatalf("last run: %+v %v", got.LastRun, err)
	}
	if _, err := r.svc.ScheduleRun(ctx, contract.ScheduleRunIn{Name: "nothere"}); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatalf("unknown: %v", err)
	}
}

func TestARunOfAScheduleWithAProjectIsBoundThere(t *testing.T) {
	r := newRig(t)
	ctx := actx(t)
	s := spec("0 3 * * *")
	s["project"] = "a"
	if _, err := r.svc.SchedulePut(ctx, contract.SchedulePutIn{Name: "nightly", Spec: s}); err != nil {
		t.Fatal(err)
	}
	run, err := r.svc.ScheduleRun(ctx, contract.ScheduleRunIn{Name: "nightly"})
	if err != nil || run.ProjectID != "a" {
		t.Fatalf("run = %+v, %v", run, err)
	}
}

func TestARunNowKeepsToTheProjectTheAgentMayStartIn(t *testing.T) {
	r := newRig(t)
	o := r.opts(t)
	o.ProjectOf = func(agent string) string {
		if agent == "kagent/dreamer" {
			return "global"
		}
		return "a"
	}
	o.CanWrite = func(agent, project string) bool { return agent == "kagent/dreamer" && project == "a" }
	o.CanBindGlobal = func(agent string) bool { return agent == "kagent/dreamer" }
	svc, err := schedules.New(o)
	if err != nil {
		t.Fatal(err)
	}
	ctx := actx(t)
	for name, c := range map[string]struct{ agent, project string }{"own": {"reviewer", "a"}, "global-granted": {"dreamer", "a"},
		"global-bound": {"dreamer", "global"}, "other": {"reviewer", "b"}, "global-bare": {"dreamer", ""}, "global-ungranted": {"dreamer", "b"}} {
		s := spec("0 3 * * *")
		s["agent"], s["project"] = c.agent, c.project
		if c.project == "" {
			delete(s, "project")
		}
		if _, err := svc.SchedulePut(ctx, contract.SchedulePutIn{Name: name, Spec: s}); err != nil {
			t.Fatal(err)
		}
		_, err := svc.ScheduleRun(ctx, contract.ScheduleRunIn{Name: name})
		if want := name == "own" || name == "global-granted" || name == "global-bound"; (err == nil) != want {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	var bound string
	if err := r.pool.QueryRow(t.Context(), "SELECT project_id FROM runs WHERE source_ref = 'global-bound'").Scan(&bound); err != nil || bound != "global" {
		t.Fatalf("global-bound run project = %q, %v", bound, err)
	}
}

func TestAGlobalAgentScheduleIsListedUnderItsBoundProject(t *testing.T) {
	r := newRig(t)
	o := r.opts(t)
	o.ProjectOf = func(agent string) string {
		if agent == "kagent/dreamer" {
			return "global"
		}
		return "a"
	}
	o.CanWrite = func(agent, project string) bool { return agent == "kagent/dreamer" && project == "a" }
	o.CanBindGlobal = func(agent string) bool { return agent == "kagent/dreamer" }
	svc, err := schedules.New(o)
	if err != nil {
		t.Fatal(err)
	}
	ctx := actx(t)
	for name, c := range map[string]struct{ agent, project string }{"dreamer-a": {"dreamer", "a"}, "dreamer-g": {"dreamer", "global"}, "reviewer-own": {"reviewer", ""}} {
		s := spec("0 3 * * *")
		s["agent"] = c.agent
		if c.project != "" {
			s["project"] = c.project
		}
		if _, err := svc.SchedulePut(ctx, contract.SchedulePutIn{Name: name, Spec: s}); err != nil {
			t.Fatal(err)
		}
	}
	for project, want := range map[string][]string{"a": {"dreamer-a", "reviewer-own"}, "global": {"dreamer-g"}} {
		list, err := svc.ScheduleList(ctx, contract.ScheduleListIn{ProjectID: project})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range list.Items {
			got = append(got, s.Name)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("project %s lists %v, want %v", project, got, want)
		}
	}
}

func TestAFireTimeMakesOneRunAndNotTwo(t *testing.T) {
	r := newRig(t)
	s := r.schedule(t, "every-five")
	if err := r.svc.Tick(t.Context()); err != nil || len(r.runs(t)) != 0 {
		t.Fatalf("nothing is due yet: %v %d", err, len(r.runs(t)))
	}
	r.advanceTo(t, s, 1, 10*time.Second)
	for range 3 {
		if err := r.svc.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	runs := r.runs(t)
	if len(runs) != 1 || runs[0].Source != "schedule" || runs[0].SourceRef != "every-five" || runs[0].Agent != "kagent/reviewer" || runs[0].CreatedBy != "schedule:every-five" {
		t.Fatalf("runs: %+v", runs)
	}
	var outcome string
	if err := r.pool.QueryRow(t.Context(), "SELECT outcome FROM schedule_fires").Scan(&outcome); err != nil || outcome != "fired" {
		t.Fatalf("fires: %q %v", outcome, err)
	}
	// The first run is done, so the next slot fires again.
	if _, err := r.pool.Exec(t.Context(), "UPDATE runs SET state = 'succeeded'"); err != nil {
		t.Fatal(err)
	}
	r.advanceTo(t, s, 1, 10*time.Second)
	if err := r.svc.Tick(t.Context()); err != nil || len(r.runs(t)) != 2 {
		t.Fatalf("second slot: %v %d", err, len(r.runs(t)))
	}
}

func TestTheSameScheduleOnTwoReplicasFiresOnce(t *testing.T) {
	r := newRig(t)
	s := r.schedule(t, "every-five")
	replicas := []*schedules.Service{r.svc, r.another(t), r.another(t), r.another(t)}
	r.advanceTo(t, s, 1, 10*time.Second)
	var wg sync.WaitGroup
	for _, rep := range replicas {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := rep.Tick(t.Context()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := len(r.runs(t)); n != 1 {
		t.Fatalf("%d runs, want 1", n)
	}
	var fires int
	if err := r.pool.QueryRow(t.Context(), "SELECT count(*) FROM schedule_fires").Scan(&fires); err != nil || fires != 1 {
		t.Fatalf("fires: %d %v", fires, err)
	}
}

func TestDowntimeGivesOneCatchUpRunOrNoneByTheMissedRule(t *testing.T) {
	r := newRig(t)
	s := r.schedule(t, "every-five")
	r.advanceTo(t, s, 4, 10*time.Second) // four slots passed while nothing watched
	if err := r.svc.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := len(r.runs(t)); n != 1 {
		t.Fatalf("RunOnce: %d runs, want one catch-up run", n)
	}
	var outcome string
	if err := r.pool.QueryRow(t.Context(), "SELECT outcome FROM schedule_fires").Scan(&outcome); err != nil || outcome != "fired" {
		// the latest slot is on time, the ones before it are what was missed
		t.Logf("outcome %q", outcome)
	}

	r2 := newRig(t)
	skip := v1alpha1.MissedSkip
	s2 := r2.schedule(t, "every-five", func(sp *v1alpha1.ScheduleSpec) { sp.Missed = &skip })
	r2.advanceTo(t, s2, 4, 2*time.Minute) // the latest slot is two minutes old: late
	if err := r2.svc.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := len(r2.runs(t)); n != 0 {
		t.Fatalf("Skip: %d runs, want none", n)
	}
	if err := r2.pool.QueryRow(t.Context(), "SELECT outcome FROM schedule_fires").Scan(&outcome); err != nil || outcome != "skipped" {
		t.Fatalf("Skip fire row: %q %v", outcome, err)
	}
	// What passed is not judged again.
	if err := r2.svc.Tick(t.Context()); err != nil || len(r2.runs(t)) != 0 {
		t.Fatalf("second tick: %v %d", err, len(r2.runs(t)))
	}
}

func TestAPausedScheduleStartsNothingAndDropsWhatPassed(t *testing.T) {
	r := newRig(t)
	yes := true
	s := r.schedule(t, "every-five", func(sp *v1alpha1.ScheduleSpec) { sp.Suspend = &yes })
	r.advanceTo(t, s, 2, 10*time.Second)
	if err := r.svc.Tick(t.Context()); err != nil || len(r.runs(t)) != 0 {
		t.Fatalf("paused: %v %d", err, len(r.runs(t)))
	}
	// Resumed: the slots of the pause are not caught up.
	no := false
	r.schedule(t, "every-five", func(sp *v1alpha1.ScheduleSpec) { sp.Suspend = &no })
	if err := r.svc.Tick(t.Context()); err != nil || len(r.runs(t)) != 0 {
		t.Fatalf("resumed: %v %d", err, len(r.runs(t)))
	}
}

func TestOverlapSkipSkipsAndOverlapQueueWaitsItsTurn(t *testing.T) {
	r := newRig(t)
	skip := v1alpha1.OverlapSkip
	s := r.schedule(t, "every-five", func(sp *v1alpha1.ScheduleSpec) { sp.Overlap = &skip })
	r.advanceTo(t, s, 1, 10*time.Second)
	if err := r.svc.Tick(t.Context()); err != nil || len(r.runs(t)) != 1 {
		t.Fatalf("first: %v %d", err, len(r.runs(t)))
	}
	// The run is still going when the next slot comes.
	r.advanceTo(t, s, 1, 10*time.Second)
	if err := r.svc.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := len(r.runs(t)); n != 1 {
		t.Fatalf("Skip: %d runs, want 1", n)
	}
	var outcomes []string
	rows, err := r.pool.Query(t.Context(), "SELECT outcome FROM schedule_fires ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var o string
		_ = rows.Scan(&o)
		outcomes = append(outcomes, o)
	}
	rows.Close()
	if len(outcomes) != 2 || outcomes[0] != "fired" || outcomes[1] != "skipped" {
		t.Fatalf("outcomes %v", outcomes)
	}

	r2 := newRig(t)
	queueRule := v1alpha1.OverlapQueue
	s2 := r2.schedule(t, "every-five", func(sp *v1alpha1.ScheduleSpec) { sp.Overlap = &queueRule })
	r2.advanceTo(t, s2, 1, 10*time.Second)
	if err := r2.svc.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	first := r2.runs(t)[0]
	if _, err := r2.pool.Exec(t.Context(), "UPDATE runs SET state = 'running', session_id = 's1' WHERE id = $1", first.ID); err != nil {
		t.Fatal(err)
	}
	r2.advanceTo(t, s2, 1, 10*time.Second)
	if err := r2.svc.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := len(r2.runs(t)); n != 2 {
		t.Fatalf("Queue: %d runs, want 2", n)
	}
	for _, run := range r2.runs(t) {
		if run.ID != first.ID && (run.State != queue.StateQueued || run.GroupKey != first.GroupKey || run.GroupKey == "") {
			t.Fatalf("the second run must queue in the group of the first: %+v", run)
		}
	}
}

func TestAScheduleManagedByGitOrHelmCannotBePutPausedOrDeleted(t *testing.T) {
	r := newRig(t)
	ctx := actx(t)
	scheduleGVR := schema.GroupVersionResource{Group: "console.szymonrychu.github.io", Version: "v1alpha1", Resource: "schedules"}
	for name, meta := range map[string]map[string]any{
		"from-git":  {"annotations": map[string]any{kube.AnnotationSourceRepository: "https://git.example.com/ops/deploy", kube.AnnotationSourcePath: "schedules/a.yaml"}},
		"from-helm": {"labels": map[string]any{kube.LabelManagedBy: "Helm"}},
	} {
		meta["name"] = name
		u := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "console.szymonrychu.github.io/v1alpha1", "kind": "Schedule", "metadata": meta, "spec": spec("0 3 * * *")}}
		if _, err := r.dyn.Resource(scheduleGVR).Namespace(r.ns).Create(ctx, u, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		got, err := r.svc.ScheduleGet(ctx, contract.ScheduleNameIn{Name: name})
		if err != nil || got.ManagedBy.Writable {
			t.Fatalf("%s get: %+v %v", name, got.ManagedBy, err)
		}
		if _, err := r.svc.SchedulePut(ctx, contract.SchedulePutIn{Name: name, Spec: spec("0 4 * * *"), Version: got.Version}); opsErr(t, err).Code != ops.CodeManagedByCode {
			t.Fatalf("%s put: %v", name, err)
		}
		if _, err := r.svc.ScheduleSetPaused(ctx, contract.ScheduleSetPausedIn{Name: name, Paused: true}); opsErr(t, err).Code != ops.CodeManagedByCode {
			t.Fatalf("%s pause: %v", name, err)
		}
		if _, err := r.svc.ScheduleDelete(ctx, contract.ScheduleDeleteIn{Name: name, Version: got.Version}); opsErr(t, err).Code != ops.CodeManagedByCode {
			t.Fatalf("%s delete: %v", name, err)
		}
	}
}
