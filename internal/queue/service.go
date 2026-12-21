package queue

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/store"
)

// NotifyChannel is the NOTIFY channel that wakes dispatchers. It is a hint: they poll as well.
var NotifyChannel = strings.ReplaceAll(brand.Name, "-", "_") + "_queue"

// Service is the API of the queue. Every call that changes a run writes its event in the same
// transaction.
type Service struct {
	pool      *pgxpool.Pool
	clock     *store.Clock
	policy    atomic.Pointer[Policy]
	mask      Masker
	projectOf func(agent string) string
	declared  func(project string) bool
	unpinned  func(agent string) bool
}

func (s *Service) SetProjectOf(f func(agent string) string) { s.projectOf = f }

func (s *Service) SetDeclared(f func(project string) bool) { s.declared = f }

func (s *Service) SetUnpinned(f func(agent string) bool) { s.unpinned = f }

const defaultProject = "default"

func (s *Service) bind(ctx context.Context, tx pgx.Tx, explicit, agent string) (*string, error) {
	if s.unpinned == nil || !s.unpinned(agent) {
		return s.bound(explicit, agent), nil
	}
	if err := store.Lock(ctx, tx, store.AgentLock(agent)); err != nil {
		return nil, err
	}
	var assigned string
	err := tx.QueryRow(ctx, "SELECT project_id FROM project_agents WHERE agent = $1 FOR SHARE", agent).Scan(&assigned)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if explicit != "" && explicit != defaultProject {
			return nil, fmt.Errorf("%w: %s is not assigned to the project %s", ErrInvalid, agent, explicit)
		}
		def := defaultProject
		return &def, nil
	case err != nil:
		return nil, err
	case s.declared != nil && s.declared(assigned):
		return nil, fmt.Errorf("%w: %s is assigned to %s, which the configuration now declares; its runs are refused until it is reassigned", ErrInvalid, agent, assigned)
	case explicit != "" && explicit != assigned:
		return nil, fmt.Errorf("%w: %s is assigned to the project %s, not %s", ErrInvalid, agent, assigned, explicit)
	}
	return &assigned, nil
}

// globalProject is config.GlobalProject, which this package cannot import.
const globalProject = "global"

func (s *Service) admit(ctx context.Context, tx pgx.Tx, project *string) error {
	if project == nil || *project == globalProject || s.declared == nil || s.declared(*project) {
		return nil
	}
	var one int
	err := tx.QueryRow(ctx, "SELECT 1 FROM projects WHERE id = $1 FOR SHARE", *project).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: the project %s does not exist", ErrInvalid, *project)
	}
	return err
}

func (s *Service) projectID(agent string) *string {
	if s.projectOf == nil {
		return nil
	}
	if p := s.projectOf(agent); p != "" {
		return &p
	}
	return nil
}

func (s *Service) bound(project, agent string) *string {
	if project != "" {
		return &project
	}
	return s.projectID(agent)
}

// maxTextBytes is the longest error text that is stored, after masking.
const maxTextBytes = 500

// New returns a Service over pool. clock may be nil for the database time. mask hides secrets in
// the error texts of Capacity, Starter and the watcher before they are stored; it is required, and
// NoMask says that there is nothing to hide. It fails on a policy that cannot work, for example a
// lease that is not longer than the start timeout.
func New(pool *pgxpool.Pool, clock *store.Clock, policy Policy, mask Masker) (*Service, error) {
	if mask == nil {
		return nil, errors.New("queue: a mask function is required (NoMask hides nothing)")
	}
	s := &Service{pool: pool, clock: clock, mask: mask}
	if err := s.SetPolicy(policy); err != nil {
		return nil, err
	}
	return s, nil
}

// safe masks a text that came from outside and cuts it to a fixed length.
func (s *Service) safe(text string) string { return cut(s.mask(text), maxTextBytes) }

// Policy returns the limits in force, defaults filled in.
func (s *Service) Policy() Policy { return *s.policy.Load() }

// SetPolicy changes the limits for what is decided from now on; a policy that cannot work changes nothing.
func (s *Service) SetPolicy(p Policy) error {
	p = p.withDefaults()
	if err := p.validate(); err != nil {
		return err
	}
	s.policy.Store(&p)
	return nil
}

var sources = []string{"manual", "webhook", "schedule", "session", "matrix"}

// EventRef is the event that made or joined a run.
type EventRef struct {
	Kind       string
	Ref        string
	Summary    string
	DeliveryID *int64
}

// EnqueueInput describes the work to queue.
type EnqueueInput struct {
	// IdempotencyKey makes a repeated call return the run of the first one.
	IdempotencyKey  string
	Title           string
	Agent           string // namespace/name
	Source          string
	SourceRef       string
	GroupKey        string
	Prompt          string
	Project         string
	ProjectID       string
	Priority        int
	NotBefore       *time.Time
	NotAfter        *time.Time
	ParentSessionID string
	// ContinueSessionID makes the run continue that session, for a message to a session that no run holds.
	ContinueSessionID string
	// Event is what happened; without it the run's source is recorded as its only event.
	Event *EventRef
	// Hold overrides the grouping window of the policy.
	Hold *HoldPolicy
}

// EnqueueResult says what Enqueue did with the input.
type EnqueueResult struct {
	Run       Run
	Created   bool // a new run
	Joined    bool // added to a held or queued run of the same group and agent
	Duplicate bool // the idempotency key was used before; nothing changed
}

// truncate cuts s to at most n bytes at a character boundary.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func (s *Service) now(ctx context.Context, db store.DB) (time.Time, error) {
	return s.clock.Now(ctx, db)
}

func jsonArg(v any) any {
	switch x := v.(type) {
	case *WaitReason:
		if x == nil {
			return nil
		}
	case *Outcome:
		if x == nil {
			return nil
		}
	case *Recovery:
		if x == nil {
			return nil
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

func getRun(ctx context.Context, db store.DB, id int64, lock bool) (Run, error) {
	q := "SELECT " + runCols + " FROM runs WHERE id = $1"
	if lock {
		q += " FOR UPDATE"
	}
	r, err := store.One[Run](ctx, db, q, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	return r, err
}

func runEvent(ctx context.Context, tx pgx.Tx, typ string, r Run, actor store.Actor) error {
	a := actor
	_, err := store.AppendEvent(ctx, tx, store.NewEvent{Type: typ, Subject: store.Subject{Kind: "run", ID: strconv.FormatInt(r.ID, 10)}, Actor: &a, Data: r})
	return err
}

func heldReason(prev *WaitReason, now, until time.Time) *WaitReason {
	since := now
	if prev != nil && prev.Code == WaitHeldGrouping {
		since = prev.Since
	}
	return &WaitReason{Code: WaitHeldGrouping, Since: since, Until: &until,
		Message: "Waiting for more events of the same group until " + until.UTC().Format("15:04:05") + " UTC"}
}

// Enqueue queues work. A repeated idempotency key returns the first run. Work of a group joins the
// held or queued run of the same group and agent; while a run of the group is active, work goes
// into one follow-up run that carries the session to continue. Otherwise it makes a new run.
func (s *Service) Enqueue(ctx context.Context, actor store.Actor, in EnqueueInput) (EnqueueResult, error) {
	var res EnqueueResult
	err := store.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		res, err = s.EnqueueTx(ctx, tx, actor, in)
		return err
	})
	if err != nil {
		return EnqueueResult{}, err
	}
	s.Notify(ctx)
	return res, nil
}

// EnqueueTx is Enqueue inside the transaction of the caller, so that work and the record that
// caused it commit together. The run is not visible until the caller commits; the caller then
// calls Notify.
func (s *Service) EnqueueTx(ctx context.Context, tx pgx.Tx, actor store.Actor, in EnqueueInput) (EnqueueResult, error) {
	if in.Agent == "" || !slices.Contains(sources, in.Source) {
		return EnqueueResult{}, fmt.Errorf("%w: agent and a known source are required", ErrInvalid)
	}
	var res EnqueueResult
	now, err := s.now(ctx, tx)
	if err != nil {
		return res, err
	}
	if in.IdempotencyKey != "" {
		if err := store.Lock(ctx, tx, "idem:"+in.IdempotencyKey); err != nil {
			return res, err
		}
		var id int64
		err := tx.QueryRow(ctx, "SELECT run_id FROM idempotency_keys WHERE key = $1", in.IdempotencyKey).Scan(&id)
		if err == nil {
			res.Duplicate = true
			res.Run, err = getRun(ctx, tx, id, false)
			return res, err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return res, err
		}
	}
	hold := s.Policy().Hold
	if in.Hold != nil {
		hold = *in.Hold
	}
	ev := in.Event
	if ev == nil {
		ev = &EventRef{Kind: in.Source, Ref: in.SourceRef}
	}
	if in.GroupKey != "" {
		if err := store.Lock(ctx, tx, "group:"+in.Agent+"|"+in.GroupKey); err != nil {
			return res, err
		}
		joined, ok, err := s.join(ctx, tx, actor, in, ev, hold, now)
		if err != nil {
			return res, err
		}
		if ok {
			res.Run, res.Joined = joined, true
			return res, storeKey(ctx, tx, in.IdempotencyKey, joined.ID, now)
		}
	}
	run, err := s.create(ctx, tx, actor, in, ev, hold, now)
	if err != nil {
		return res, err
	}
	res.Run, res.Created = run, true
	if err := storeKey(ctx, tx, in.IdempotencyKey, run.ID, now); err != nil {
		return res, err
	}
	return res, runEvent(ctx, tx, "run.created", run, actor)
}

func storeKey(ctx context.Context, tx pgx.Tx, key string, runID int64, now time.Time) error {
	if key == "" {
		return nil
	}
	_, err := tx.Exec(ctx, "INSERT INTO idempotency_keys (key, run_id, created_at) VALUES ($1, $2, $3)", key, runID, now)
	return err
}

// join adds the event to the held or queued run of the group, if there is one.
func (s *Service) join(ctx context.Context, tx pgx.Tx, actor store.Actor, in EnqueueInput, ev *EventRef, hold HoldPolicy, now time.Time) (Run, bool, error) {
	r, err := store.One[Run](ctx, tx, "SELECT "+runCols+` FROM runs WHERE group_key = $1 AND agent = $2
		AND state IN ('held', 'queued') ORDER BY id LIMIT 1 FOR UPDATE`, in.GroupKey, in.Agent)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, false, nil
	}
	if err != nil {
		return Run{}, false, err
	}
	prompt := s.joinPrompt(r.Prompt, in.Prompt, r.EventCount+1)
	holdUntil, reason := r.HoldUntil, r.WaitReason
	if r.State == StateHeld {
		until := now.Add(hold.Quiet)
		if r.HoldMaxUntil != nil && until.After(*r.HoldMaxUntil) {
			until = *r.HoldMaxUntil
		}
		holdUntil, reason = &until, heldReason(r.WaitReason, now, until)
	}
	if _, err := tx.Exec(ctx, `UPDATE runs SET prompt = $2, priority = GREATEST(priority, $3), event_count = event_count + 1,
		hold_until = $4, wait_reason = $5, updated_at = $6 WHERE id = $1`,
		r.ID, prompt, in.Priority, holdUntil, jsonArg(reason), now); err != nil {
		return Run{}, false, err
	}
	if err := insertRunEvent(ctx, tx, r.ID, ev, now); err != nil {
		return Run{}, false, err
	}
	r, err = getRun(ctx, tx, r.ID, false)
	if err != nil {
		return Run{}, false, err
	}
	return r, true, runEvent(ctx, tx, "run.updated", r, actor)
}

var omittedRe = regexp.MustCompile(`\n\n\[(\d+) more events were left out of this prompt\]$`)

// joinPrompt adds the prompt of the n-th event to the prompt of a run. Past the limit on bytes or
// on events, the text of an event is left out and a last line says how many were; from the first
// one left out, every later one is, so that the prompt keeps the order of the events.
func (s *Service) joinPrompt(prompt, add string, n int) string {
	omitted := 0
	if m := omittedRe.FindStringSubmatch(prompt); m != nil {
		omitted, _ = strconv.Atoi(m[1])
		prompt = prompt[:len(prompt)-len(m[0])]
	}
	switch {
	case add == "" || add == prompt:
	case omitted > 0 || n > s.Policy().MaxEventsPerRun || len(prompt)+len("\n\n")+len(add) > s.Policy().MaxPromptBytes:
		omitted++
	case prompt == "":
		prompt = add
	default:
		prompt += "\n\n" + add
	}
	if omitted > 0 {
		prompt += fmt.Sprintf("\n\n[%d more events were left out of this prompt]", omitted)
	}
	return prompt
}

func insertRunEvent(ctx context.Context, tx pgx.Tx, runID int64, ev *EventRef, now time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO run_events (run_id, kind, ref, summary, delivery_id, at) VALUES ($1, $2, $3, $4, $5, $6)`,
		runID, ev.Kind, ev.Ref, ev.Summary, ev.DeliveryID, now)
	return err
}

func (s *Service) create(ctx context.Context, tx pgx.Tx, actor store.Actor, in EnqueueInput, ev *EventRef, hold HoldPolicy, now time.Time) (Run, error) {
	state := StateQueued
	var holdUntil, holdMax *time.Time
	var reason *WaitReason
	if in.GroupKey != "" && hold.Quiet > 0 {
		state = StateHeld
		max := now.Add(hold.Max)
		until := now.Add(hold.Quiet)
		if until.After(max) {
			until = max
		}
		holdUntil, holdMax, reason = &until, &max, heldReason(nil, now, until)
	}
	var parent *int64
	continueSession := in.ContinueSessionID
	if in.GroupKey != "" {
		var pid int64
		var psess string
		err := tx.QueryRow(ctx, `SELECT id, session_id FROM runs WHERE group_key = $1 AND agent = $2
			AND state IN ('starting', 'running', 'waiting_approval', 'waiting_input', 'recovering') ORDER BY id DESC LIMIT 1`,
			in.GroupKey, in.Agent).Scan(&pid, &psess)
		if err == nil {
			parent, continueSession = &pid, psess
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return Run{}, err
		}
	}
	bound, err := s.bind(ctx, tx, in.ProjectID, in.Agent)
	if err != nil {
		return Run{}, err
	}
	if err := s.admit(ctx, tx, bound); err != nil {
		return Run{}, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO runs (title, agent, source, source_ref, state, priority, group_key, prompt, wait_reason,
			parent_run_id, parent_session_id, continue_session_id, max_attempts, created_by, created_at, queued_at, event_count,
			hold_until, hold_max_until, not_before, project, not_after, project_id, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $15, 1, $16, $17, $18, $19, $20, $21, $15) RETURNING id`,
		in.Title, in.Agent, in.Source, in.SourceRef, string(state), in.Priority, in.GroupKey, truncate(in.Prompt, s.Policy().MaxPromptBytes), jsonArg(reason),
		parent, in.ParentSessionID, continueSession, s.Policy().Recovery.MaxAttempts, actor.Subject, now,
		holdUntil, holdMax, in.NotBefore, in.Project, in.NotAfter, bound).Scan(&id)
	if err != nil {
		return Run{}, err
	}
	if err := insertRunEvent(ctx, tx, id, ev, now); err != nil {
		return Run{}, err
	}
	return getRun(ctx, tx, id, false)
}

// Notify wakes the dispatchers. It is a hint only: they poll as well.
func (s *Service) Notify(ctx context.Context) {
	// A hint only: a lost one costs one poll interval.
	_, _ = s.pool.Exec(ctx, "SELECT pg_notify($1, '')", NotifyChannel)
}

// ReleaseHeld moves the held runs whose quiet period or maximum has ended to queued and returns
// how many it moved.
func (s *Service) ReleaseHeld(ctx context.Context) (int, error) {
	var n int
	err := store.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		now, err := s.now(ctx, tx)
		if err != nil {
			return err
		}
		runs, err := store.Many[Run](ctx, tx, `UPDATE runs SET state = 'queued', queued_at = $1, wait_reason = NULL, hold_until = NULL,
			updated_at = $1 WHERE state = 'held' AND hold_until <= $1 RETURNING `+runCols, now)
		if err != nil {
			return err
		}
		n = len(runs)
		for _, r := range runs {
			if err := runEvent(ctx, tx, "run.updated", r, store.System); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

// Get returns one run.
func (s *Service) Get(ctx context.Context, id int64) (Run, error) {
	return getRun(ctx, s.pool, id, false)
}

// RunEvents lists what joined a run, oldest first.
func (s *Service) RunEvents(ctx context.Context, runID int64) ([]RunEvent, error) {
	return store.Many[RunEvent](ctx, s.pool, `SELECT id, run_id, kind, ref, summary, delivery_id, at FROM run_events WHERE run_id = $1 ORDER BY id`, runID)
}

// Attempts lists the attempts of a run, oldest first.
func (s *Service) Attempts(ctx context.Context, runID int64) ([]Attempt, error) {
	return store.Many[Attempt](ctx, s.pool, "SELECT "+attemptCols+" FROM run_attempts WHERE run_id = $1 ORDER BY number", runID)
}

// ListFilter selects runs. Newest first; Cursor is the Next of the previous page.
type ListFilter struct {
	States   []State
	Agent    string
	GroupKey string
	Source   string
	// SourceRef, SessionID and Since narrow the list further; empty values select everything.
	SourceRef string
	SessionID string
	// ContinueSessionID selects the runs that continue that session: the messages queued for it.
	ContinueSessionID string
	Since             time.Time
	Within            []string
	ProjectID         string
	Limit             int
	Cursor            string
}

// Page is one page of runs. Next is empty on the last page.
type Page struct {
	Runs []Run  `json:"runs"`
	Next string `json:"next,omitempty"`
}

const defaultPageSize, maxPageSize = 50, 200

// List returns the runs that match f, newest first.
func (s *Service) List(ctx context.Context, f ListFilter) (Page, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = defaultPageSize
	}
	limit = min(limit, maxPageSize)
	var before int64 = 1<<63 - 1
	if f.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(f.Cursor)
		if err == nil {
			before, err = strconv.ParseInt(string(raw), 10, 64)
		}
		if err != nil {
			return Page{}, fmt.Errorf("%w: cursor", ErrInvalid)
		}
	}
	var since *time.Time
	if !f.Since.IsZero() {
		since = &f.Since
	}
	states := make([]string, len(f.States))
	for i, st := range f.States {
		states[i] = string(st)
	}
	runs, err := store.Many[Run](ctx, s.pool, "SELECT "+runCols+` FROM runs WHERE id < $1
		AND (cardinality($2::text[]) = 0 OR state = ANY($2)) AND ($3 = '' OR agent = $3)
		AND ($4 = '' OR group_key = $4) AND ($5 = '' OR source = $5) AND ($6 = '' OR source_ref = $6) AND ($7 = '' OR session_id = $7)
		AND ($8::timestamptz IS NULL OR created_at >= $8) AND ($10::text[] IS NULL OR session_id = ANY($10) OR parent_session_id = ANY($10))
		AND ($11 = '' OR project_id = $11) AND ($12 = '' OR continue_session_id = $12) ORDER BY id DESC LIMIT $9`,
		before, states, f.Agent, f.GroupKey, f.Source, f.SourceRef, f.SessionID, since, limit+1, f.Within, f.ProjectID, f.ContinueSessionID)
	if err != nil {
		return Page{}, err
	}
	page := Page{Runs: runs}
	if len(runs) > limit {
		page.Runs = runs[:limit]
		page.Next = base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(runs[limit-1].ID, 10)))
	}
	return page, nil
}

// ReportsSubject is the actor of the notices of ended runs; a run it queued is never reported.
var ReportsSubject = brand.Name + "-reports"

// finish ends the attempts that are still open, writes the end of the run and the row that reports it.
func finish(ctx context.Context, tx pgx.Tx, id int64, to State, o Outcome, now time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE run_attempts SET state = 'ended', ended_at = $2, end_reason = $3
		WHERE run_id = $1 AND state <> 'ended'`, id, now, o.Code); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE runs SET state = $2, outcome = $3, finished_at = $4, wait_reason = NULL, lease_owner = '',
		lease_until = NULL, slot_until = NULL, updated_at = $4 WHERE id = $1`, id, string(to), jsonArg(&o), now); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO run_reports (run_id, created_at) SELECT id, $2 FROM runs WHERE id = $1 AND source <> 'matrix'
		AND NOT (source = 'session' AND source_ref = $3) ON CONFLICT DO NOTHING`, id, now, ReportsSubject)
	return err
}

// Cancel cancels a run. A held or queued run is cancelled at once. Any other run that has not
// finished is not ended here: the request is stored on the run (and answered at once), and the
// dispatcher settles it, because only it knows whether a session exists. It cancels the run when
// nothing was sent, and stops the session first when something was.
func (s *Service) Cancel(ctx context.Context, actor store.Actor, id int64) (Run, error) {
	return s.change(ctx, actor, id, nil, func(tx pgx.Tx, r Run, now time.Time) error {
		if r.State.Terminal() {
			return fmt.Errorf("%w: run %d is %s", ErrConflict, id, r.State)
		}
		return cancelTx(ctx, tx, actor, r, now)
	})
}

func cancelTx(ctx context.Context, tx pgx.Tx, actor store.Actor, r Run, now time.Time) error {
	if r.State.Active() {
		_, err := tx.Exec(ctx, "UPDATE runs SET cancel_requested_at = COALESCE(cancel_requested_at, $2), updated_at = $2 WHERE id = $1", r.ID, now)
		return err
	}
	return finish(ctx, tx, r.ID, StateCancelled, Outcome{Code: "cancelled", Message: "cancelled by " + actor.Subject}, now)
}

// ClearFilter selects the runs Clear cancels: those in States (every state that has not finished
// when empty), of the session SessionID when it is set.
type ClearFilter struct {
	States    []State
	SessionID string
}

// ClearResult counts what Clear did.
type ClearResult struct {
	Cancelled       int
	CancelRequested int
}

// Clear cancels the matching runs in one transaction the way Cancel does: held and queued runs at
// once, the others by a stored request the dispatcher settles.
func (s *Service) Clear(ctx context.Context, actor store.Actor, f ClearFilter) (ClearResult, error) {
	states := make([]string, 0, len(f.States))
	for _, st := range f.States {
		if st.Terminal() {
			return ClearResult{}, fmt.Errorf("%w: state %s has finished", ErrInvalid, st)
		}
		states = append(states, string(st))
	}
	var out ClearResult
	err := store.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		out = ClearResult{}
		now, err := s.now(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id FROM runs WHERE state NOT IN ('succeeded', 'failed', 'cancelled')
			AND (cardinality($1::text[]) = 0 OR state = ANY($1)) AND ($2 = '' OR session_id = $2 OR continue_session_id = $2)
			ORDER BY id`, states, f.SessionID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range ids {
			r, err := getRun(ctx, tx, id, true)
			if err != nil {
				return err
			}
			if r.State.Terminal() {
				continue
			}
			if err := cancelTx(ctx, tx, actor, r, now); err != nil {
				return err
			}
			if r.State.Active() {
				out.CancelRequested++
			} else {
				out.Cancelled++
			}
			updated, err := getRun(ctx, tx, id, false)
			if err != nil {
				return err
			}
			if err := runEvent(ctx, tx, "run.updated", updated, actor); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// Release ends a run whose session could not be stopped, for an admin who takes the responsibility:
// the session may still be running. It needs a stop that was tried and did not work.
func (s *Service) Release(ctx context.Context, actor store.Actor, id int64) (Run, error) {
	return s.change(ctx, actor, id, nil, func(tx pgx.Tx, r Run, now time.Time) error {
		if !r.State.Active() || r.LastStopError == "" {
			return fmt.Errorf("%w: run %d is %s and has no stop that failed", ErrConflict, id, r.State)
		}
		return finish(ctx, tx, id, StateCancelled, Outcome{Code: "released", Message: fmt.Sprintf(
			"released by %s although the stop of the session was not confirmed (last error: %s); the session may still be running in the agent platform",
			actor.Subject, r.LastStopError)}, now)
	})
}

const activeStates = "state IN ('starting', 'running', 'waiting_approval', 'waiting_input', 'recovering')"

// KagentReach shows on the active runs that the agent platform does not answer since a time, or, with
// nil, that it answers again. A run that waits for its stop keeps the reason the dispatcher gave it.
// It is the Mark of the record in package reach and runs in the transaction of the observation.
func (s *Service) KagentReach(ctx context.Context, tx pgx.Tx, since *time.Time, now time.Time) error {
	var reason *WaitReason
	which := "wait_reason->>'code' = 'kagent_unavailable' AND last_stop_error = ''"
	if since != nil {
		which = "wait_reason IS NULL"
		reason = &WaitReason{Code: WaitKagentUnavailable, Since: *since, Message: fmt.Sprintf(
			"The agent platform has not answered since %s UTC. The run keeps its state and goes on when it answers; it can be cancelled", since.UTC().Format("2006-01-02 15:04:05"))}
	}
	runs, err := store.Many[Run](ctx, tx, "UPDATE runs SET wait_reason = $1, updated_at = $2 WHERE "+activeStates+" AND "+which+" RETURNING "+runCols, jsonArg(reason), now)
	if err != nil {
		return err
	}
	for _, r := range runs {
		if err := runEvent(ctx, tx, "run.updated", r, store.System); err != nil {
			return err
		}
	}
	return nil
}

// SetPriority changes the priority of a run that has not started.
func (s *Service) SetPriority(ctx context.Context, actor store.Actor, id int64, priority int) (Run, error) {
	return s.change(ctx, actor, id, nil, func(tx pgx.Tx, r Run, now time.Time) error {
		if r.State != StateHeld && r.State != StateQueued {
			return fmt.Errorf("%w: run %d is %s", ErrConflict, id, r.State)
		}
		_, err := tx.Exec(ctx, "UPDATE runs SET priority = $2, updated_at = $3 WHERE id = $1", id, priority, now)
		return err
	})
}

var transitions = map[State][]State{
	StateRunning:         {StateWaitingApproval, StateWaitingInput, StateSucceeded, StateFailed},
	StateWaitingApproval: {StateRunning, StateSucceeded, StateFailed},
	StateWaitingInput:    {StateRunning, StateSucceeded, StateFailed},
}

// Transition moves a started run on: the run watcher uses it when a run waits for a person, works
// again, or ends. A failed run needs an outcome. attempt is the attempt the caller watched: a run that
// has moved on to another one is not changed, and a run that recovers is changed only by its recovery.
func (s *Service) Transition(ctx context.Context, actor store.Actor, id int64, attempt int, to State, outcome *Outcome, also ...Also) (Run, error) {
	if to == StateFailed && outcome == nil {
		return Run{}, fmt.Errorf("%w: a failed run needs an outcome", ErrInvalid)
	}
	return s.change(ctx, actor, id, also, func(tx pgx.Tx, r Run, now time.Time) error {
		if r.Attempt != attempt {
			return fmt.Errorf("%w: run %d is at attempt %d, not %d", ErrConflict, id, r.Attempt, attempt)
		}
		if !slices.Contains(transitions[r.State], to) {
			return fmt.Errorf("%w: run %d cannot go from %s to %s", ErrConflict, id, r.State, to)
		}
		if !to.Terminal() {
			_, err := tx.Exec(ctx, "UPDATE runs SET state = $2, updated_at = $3 WHERE id = $1", id, string(to), now)
			return err
		}
		if r.CancelRequestedAt != nil { // the cancel wins, and the outcome says what happened
			return finishStopped(ctx, tx, r, Outcome{Code: "cancelled",
				Message: fmt.Sprintf("cancelled on request; the turn ended by itself (%s) before the session was stopped", to)}, now)
		}
		o := Outcome{Code: string(to), Message: string(to)}
		if outcome != nil {
			o = *outcome
		}
		return finish(ctx, tx, id, to, o, now)
	})
}

// errNoChange is returned by the function of change when it decided to write nothing; change
// rolls back and passes it on.
var errNoChange = errors.New("no change")

// Also is written in the transaction of a change of a run, after it, with the run as it is then, so that what
// belongs to the change (the state of the session of the run) is never apart from it. A run is locked before
// anything that Also locks.
type Also func(ctx context.Context, tx pgx.Tx, r Run) error

// change locks a run, applies f, runs also, and writes the run.updated event of the result.
func (s *Service) change(ctx context.Context, actor store.Actor, id int64, also []Also, f func(pgx.Tx, Run, time.Time) error) (Run, error) {
	var out Run
	err := store.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		now, err := s.now(ctx, tx)
		if err != nil {
			return err
		}
		r, err := getRun(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := f(tx, r, now); err != nil {
			if err == errNoChange {
				out = r
			}
			return err
		}
		if out, err = getRun(ctx, tx, id, false); err != nil {
			return err
		}
		for _, a := range also {
			if err := a(ctx, tx, out); err != nil {
				return err
			}
		}
		return runEvent(ctx, tx, "run.updated", out, actor)
	})
	return out, err
}

// Retry makes a new queued run from a failed or cancelled one. It continues the session of the old
// run when there was one.
func (s *Service) Retry(ctx context.Context, actor store.Actor, id int64) (Run, error) {
	var out Run
	err := store.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		now, err := s.now(ctx, tx)
		if err != nil {
			return err
		}
		old, err := getRun(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if old.State != StateFailed && old.State != StateCancelled {
			return fmt.Errorf("%w: run %d is %s", ErrConflict, id, old.State)
		}
		bound, err := s.bind(ctx, tx, old.ProjectID, old.Agent)
		if err != nil {
			return err
		}
		if err := s.admit(ctx, tx, bound); err != nil {
			return err
		}
		var newID int64
		err = tx.QueryRow(ctx, `INSERT INTO runs (title, agent, source, source_ref, state, priority, group_key, prompt, parent_run_id,
				parent_session_id, continue_session_id, max_attempts, created_by, created_at, queued_at, event_count, project, project_id, updated_at)
			VALUES ($1, $2, $3, $4, 'queued', $5, $6, $7, $8, $9, $10, $11, $12, $13, $13, 1, $14, $15, $13) RETURNING id`,
			old.Title, old.Agent, old.Source, old.SourceRef, old.Priority, old.GroupKey, old.Prompt, old.ID,
			old.ParentSessionID, old.SessionID, s.Policy().Recovery.MaxAttempts, actor.Subject, now, old.Project, bound).Scan(&newID)
		if err != nil {
			return err
		}
		if err := insertRunEvent(ctx, tx, newID, &EventRef{Kind: "retry", Ref: strconv.FormatInt(id, 10)}, now); err != nil {
			return err
		}
		if out, err = getRun(ctx, tx, newID, false); err != nil {
			return err
		}
		return runEvent(ctx, tx, "run.created", out, actor)
	})
	if err == nil {
		s.Notify(ctx)
	}
	return out, err
}

// Pause is a stored pause of the queue.
type Pause struct {
	Agent    string    `json:"agent" db:"agent"` // empty: every agent
	PausedAt time.Time `json:"paused_at" db:"paused_at"`
	PausedBy string    `json:"paused_by" db:"paused_by"`
	Reason   string    `json:"reason" db:"reason"`
}

// Pause stops the dispatcher from starting runs of agent, or of every agent when agent is empty.
// Runs that are active go on.
func (s *Service) Pause(ctx context.Context, actor store.Actor, agent, reason string) error {
	return store.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		now, err := s.now(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO queue_pauses (agent, paused_at, paused_by, reason) VALUES ($1, $2, $3, $4)
			ON CONFLICT (agent) DO UPDATE SET reason = EXCLUDED.reason`, agent, now, actor.Subject, reason); err != nil {
			return err
		}
		return queueEvent(ctx, tx, actor, "paused", agent)
	})
}

// Resume undoes Pause. Resuming what is not paused is not an error.
func (s *Service) Resume(ctx context.Context, actor store.Actor, agent string) error {
	err := store.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "DELETE FROM queue_pauses WHERE agent = $1", agent)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return queueEvent(ctx, tx, actor, "resumed", agent)
	})
	if err == nil {
		s.Notify(ctx)
	}
	return err
}

func queueEvent(ctx context.Context, tx pgx.Tx, actor store.Actor, what, agent string) error {
	pauses, err := store.Many[Pause](ctx, tx, "SELECT agent, paused_at, paused_by, reason FROM queue_pauses ORDER BY agent")
	if err != nil {
		return err
	}
	a := actor
	_, err = store.AppendEvent(ctx, tx, store.NewEvent{Type: "queue.updated", Subject: store.Subject{Kind: "queue", ID: "queue"}, Actor: &a,
		Data: map[string]any{"change": what, "agent": agent, "pauses": pauses}})
	return err
}

// Pauses lists the pauses in force.
func (s *Service) Pauses(ctx context.Context) ([]Pause, error) {
	return store.Many[Pause](ctx, s.pool, "SELECT agent, paused_at, paused_by, reason FROM queue_pauses ORDER BY agent")
}

// HeldSlots counts, per pool, the runs that hold a slot: the same ones the dispatcher counts as handed
// out, so that the substrate showing them late does not show the pool emptier than the queue.
func (s *Service) HeldSlots(ctx context.Context) (map[string]int, error) {
	now, err := s.now(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	rows, err := store.Many[struct {
		Pool string `db:"pool"`
		N    int    `db:"n"`
	}](ctx, s.pool, `SELECT pool, count(*)::int AS n FROM runs WHERE pool <> '' AND (state = 'starting'
		OR (state IN ('running', 'waiting_approval', 'waiting_input', 'recovering') AND slot_until > $1)) GROUP BY pool`, now)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, r := range rows {
		out[r.Pool] = r.N
	}
	return out, nil
}

// PoolPlaces is the number of places in use in a pool that the substrate shows as used and runs hold,
// never above the places the pool reports; the note says what is true when more runs hold one than that.
func PoolPlaces(total, substrateUsed, held int) (used int, note string) {
	used = max(substrateUsed, held)
	switch {
	case used <= total:
		return used, ""
	case total == 0:
		return 0, fmt.Sprintf("the size of the pool is not known; %d runs hold a place", used)
	}
	return total, fmt.Sprintf("%d runs hold a place but the pool reports only %d: it has shrunk", used, total)
}

// QuotaUsage is the count of one group of one agent against its quota.
type QuotaUsage struct {
	Agent     string        `json:"agent"`
	GroupKey  string        `json:"group_key"`
	Used      int           `json:"used"`
	Limit     int           `json:"limit"` // 0: no limit is set
	Window    time.Duration `json:"window"`
	ResetsAt  *time.Time    `json:"resets_at,omitempty"` // when the oldest counted run leaves the window
	Exhausted bool          `json:"exhausted"`
}

const defaultQuotaWindow = 24 * time.Hour

func (s *Service) quotaWindow(agent string) time.Duration {
	if q, ok := s.Policy().Quotas[agent]; ok && q.Window > 0 {
		return q.Window
	}
	return defaultQuotaWindow
}

// Quotas lists the groups that have started runs inside their window.
func (s *Service) Quotas(ctx context.Context) ([]QuotaUsage, error) {
	now, err := s.now(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	type row struct {
		Agent     string    `db:"agent"`
		GroupKey  string    `db:"group_key"`
		StartedAt time.Time `db:"started_at"`
	}
	rows, err := store.Many[row](ctx, s.pool, "SELECT agent, group_key, started_at FROM quotas WHERE cleared_at IS NULL ORDER BY agent, group_key, started_at")
	if err != nil {
		return nil, err
	}
	var out []QuotaUsage
	index := map[[2]string]int{}
	for _, r := range rows {
		window := s.quotaWindow(r.Agent)
		if !r.StartedAt.After(now.Add(-window)) {
			continue
		}
		k := [2]string{r.Agent, r.GroupKey}
		i, ok := index[k]
		if !ok {
			i = len(out)
			index[k] = i
			resets := r.StartedAt.Add(window)
			out = append(out, QuotaUsage{Agent: r.Agent, GroupKey: r.GroupKey, Window: window, Limit: s.Policy().Quotas[r.Agent].Max, ResetsAt: &resets})
		}
		out[i].Used++
	}
	for i := range out {
		out[i].Exhausted = out[i].Limit > 0 && out[i].Used >= out[i].Limit
	}
	return out, nil
}

// ResetQuota clears the counted runs of one group of one agent and returns how many it cleared.
func (s *Service) ResetQuota(ctx context.Context, actor store.Actor, agent, groupKey string) (int, error) {
	var n int
	err := store.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		now, err := s.now(ctx, tx)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "UPDATE quotas SET cleared_at = $3 WHERE agent = $1 AND group_key = $2 AND cleared_at IS NULL", agent, groupKey, now)
		if err != nil {
			return err
		}
		n = int(tag.RowsAffected())
		if n == 0 {
			return nil
		}
		return queueEvent(ctx, tx, actor, "quota_reset", agent+" "+groupKey)
	})
	if err == nil && n > 0 {
		s.Notify(ctx)
	}
	return n, err
}

// Waiting is a run that waits, with its place and its reason.
type Waiting struct {
	RunID             int64       `json:"run_id"`
	Title             string      `json:"title"`
	Agent             string      `json:"agent"`
	State             State       `json:"state"`
	Priority          int         `json:"priority"`
	GroupKey          string      `json:"group_key"`
	QueuedAt          time.Time   `json:"queued_at"`
	Position          int         `json:"position"`
	Reason            *WaitReason `json:"reason,omitempty"`
	ContinueSessionID string      `json:"continue_session_id,omitempty"`
}

// Snapshot is the state of the queue at one moment.
type Snapshot struct {
	Counts            map[State]int `json:"counts"`
	Waiting           []Waiting     `json:"waiting"`
	Paused            []string      `json:"paused"` // agents; the empty string is every agent
	OldestWaitSeconds int64         `json:"oldest_wait_seconds"`
}

// Snapshot counts the runs by state and lists the waiting ones in the order the dispatcher takes
// them: queued runs by priority and age, then held runs.
func (s *Service) Snapshot(ctx context.Context, project string) (Snapshot, error) {
	snap := Snapshot{Counts: map[State]int{}, Paused: []string{}}
	now, err := s.now(ctx, s.pool)
	if err != nil {
		return snap, err
	}
	type count struct {
		State State `db:"state"`
		N     int   `db:"n"`
	}
	counts, err := store.Many[count](ctx, s.pool, "SELECT state, count(*)::int AS n FROM runs WHERE $1 = '' OR project_id = $1 GROUP BY state", project)
	if err != nil {
		return snap, err
	}
	for _, c := range counts {
		snap.Counts[c.State] = c.N
	}
	runs, err := store.Many[Run](ctx, s.pool, "SELECT "+runCols+` FROM runs WHERE state IN ('queued', 'held') AND ($1 = '' OR project_id = $1)
		ORDER BY (state = 'held'), priority DESC, queued_at, id`, project)
	if err != nil {
		return snap, err
	}
	for i, r := range runs {
		snap.Waiting = append(snap.Waiting, Waiting{RunID: r.ID, Title: r.Title, Agent: r.Agent, State: r.State, Priority: r.Priority,
			GroupKey: r.GroupKey, QueuedAt: r.QueuedAt, Position: i + 1, Reason: r.WaitReason, ContinueSessionID: r.ContinueSessionID})
		if w := int64(now.Sub(r.QueuedAt).Seconds()); w > snap.OldestWaitSeconds {
			snap.OldestWaitSeconds = w
		}
	}
	pauses, err := s.Pauses(ctx)
	if err != nil {
		return snap, err
	}
	for _, p := range pauses {
		snap.Paused = append(snap.Paused, p.Agent)
	}
	return snap, nil
}
