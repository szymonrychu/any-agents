// Package sessions serves contract.Sessions and contract.Agents, and watches the sessions of the
// running runs.
//
// New returns a *Service for the operations. Watcher.Run is the background loop (the leader runs
// it): it follows every running turn, stores its masked items with a per-session sequence, keeps
// what each session is doing, and drives the recovery that queue.Recover decides. SyncLoop lists
// the sessions kagent has that were started elsewhere, as roots with an unknown origin.
package sessions

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/events"
	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/lineage"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/reach"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/store"
)

// Options configure New.
type Options struct {
	Pool   *pgxpool.Pool
	Queue  *queue.Service
	Kagent *kagent.Client
	// Capacity gives the agents and their pools.
	Capacity *kagent.CapacitySource
	Hub      *events.Hub
	// Reach is the record of when kagent answers; the watcher asks it before it decides anything.
	Reach *reach.Record
	// Clock is the time the queue uses; the watcher judges silence by it.
	Clock *store.Clock
	// Mask hides secrets in text that came from outside before it is shown or stored.
	Mask func(string) string
	// Poll is how often the watcher looks at a running session besides its stream (5 s).
	Poll time.Duration
	// InboxClaimCap is how long a send keeps waiting for a message the harness claimed but did not ack (2m).
	InboxClaimCap time.Duration
	// InboxTimeout is how long a send waits for the harness to ack a message of a running session (20s).
	InboxTimeout time.Duration
	// TranscriptRetention is how old an item may be to be stored from kagent; zero keeps all.
	TranscriptRetention time.Duration
	// Reads says which agents an agent may also read the sessions of.
	Reads     map[string][]string
	ProjectOf func(agent string) string
	Binding   func(agent string) string
	CanWrite  func(agent, project string) bool
	// CrossRead says which global agents read every project once their session is bound to global.
	CrossRead func(agent string) bool
	// WakeAgents are the agents that a spec wake may reach.
	WakeAgents []string
	// RecentWithin is how long after its last activity a session still takes a wake.
	RecentWithin time.Duration
	// WakeSpawnsPerHour caps the sessions that the wakes of one group may spawn in an hour.
	WakeSpawnsPerHour int
	// WakesPerGroupPerHour and WakesPerTenantPerHour cap every wake, sends and joins included.
	WakesPerGroupPerHour  int
	WakesPerTenantPerHour int
}

func (s *Service) projectID(agent string) *string {
	if s.o.Binding == nil {
		return nil
	}
	if p := s.o.Binding(agent); p != "" {
		return &p
	}
	return nil
}

// Service implements contract.Sessions and contract.Agents.
type Service struct {
	o     Options
	since map[kagent.AgentRef]time.Time
	// agents are the agents of the sessions kagent had at the last full read of its session list.
	agents map[kagent.AgentRef]bool
}

var (
	_ contract.Sessions = (*Service)(nil)
	_ contract.Agents   = (*Service)(nil)
)

// New returns the service. Pool, Queue, Kagent, Capacity, Hub, Reach, Clock and Mask are required.
func New(o Options) *Service {
	if o.Pool == nil || o.Queue == nil || o.Kagent == nil || o.Capacity == nil || o.Hub == nil || o.Reach == nil || o.Mask == nil || o.Clock == nil {
		panic("sessions: Pool, Queue, Kagent, Capacity, Hub, Reach, Clock and Mask are required")
	}
	if o.InboxClaimCap <= 0 {
		o.InboxClaimCap = 2 * time.Minute
	}
	if o.InboxTimeout <= 0 {
		o.InboxTimeout = 20 * time.Second
	}
	if o.Poll <= 0 {
		o.Poll = 5 * time.Second
	}
	return &Service{o: o}
}

// kagentErr maps what the kagent client says to the errors of the API; the text of kagent is never passed on.
func kagentErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, kagent.ErrSessionGone):
		return ops.NotFound("kagent has no such session any more")
	case errors.Is(err, kagent.ErrBusy):
		return ops.Conflict("kagent is busy with the session", nil)
	case errors.Is(err, kagent.ErrInvalid):
		return ops.Conflict("kagent refused: "+kagentReason(err), nil)
	case errors.Is(err, kagent.ErrSlotsFull), errors.Is(err, kagent.ErrUnavailable), errors.Is(err, kagent.ErrNotAccepted):
		return ops.Unavailable("kagent did not answer")
	}
	return err
}

func kagentReason(err error) string {
	_, after, ok := strings.Cut(err.Error(), ": ")
	if !ok {
		return "the request cannot work as it is"
	}
	return after
}

func offsetCursor(c string) (int, error) {
	if c == "" {
		return 0, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(c)
	n, aerr := strconv.Atoi(string(raw))
	if err != nil || aerr != nil || n < 0 {
		return 0, ops.Invalid("cursor is not one this service gave out")
	}
	return n, nil
}

func nextOffset(n int) string { return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(n))) }

// ---- list, tree, get ----

// SessionList implements contract.Sessions: most recently active first, or oldest first with oldest.
func (s *Service) SessionList(ctx context.Context, in contract.SessionListIn) (ops.List[contract.Session], error) {
	var afterAt *time.Time
	var afterID string
	if in.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(in.Cursor)
		ts, id, ok := strings.Cut(string(raw), "|")
		at, perr := time.Parse(time.RFC3339Nano, ts)
		if err != nil || !ok || perr != nil {
			return ops.List[contract.Session]{}, ops.Invalid("cursor is not one this service gave out")
		}
		afterAt, afterID = &at, id
	}
	var since *time.Time
	if !in.Since.IsZero() {
		since = &in.Since
	}
	var after *time.Time
	if !in.After.IsZero() {
		after = &in.After
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	scope, err := lineage.Of(ctx, s.o.Pool, s.o.Reads, s.o.ProjectOf, s.o.CrossRead)
	if err != nil {
		return ops.List[contract.Session]{}, err
	}
	pin, err := lineage.ReadProject(ctx, s.o.Pool, s.o.ProjectOf, s.o.CrossRead, in.ProjectID)
	if err != nil {
		return ops.List[contract.Session]{}, err
	}
	cmp, dir := "<", "DESC"
	if in.Oldest {
		cmp, dir = ">", "ASC"
	}
	rows, err := store.Many[row](ctx, s.o.Pool, "SELECT "+rowCols+` FROM sessions s
		WHERE ($9 OR s.id = ANY($10)) AND ($1 = '' OR s.agent = $1) AND ($2 = '' OR s.state = $2) AND ($2 = 'deleted' OR s.state <> 'deleted')
		AND (NOT $3 OR s.parent_session_id IS NULL) AND ($4 OR NOT s.archived) AND ($5::timestamptz IS NULL OR s.last_activity_at >= $5)
		AND ($6::timestamptz IS NULL OR (s.last_activity_at, s.id) `+cmp+` ($6, $7)) AND ($11::timestamptz IS NULL OR s.last_activity_at > $11)
		AND ($12 = '' OR s.project_id = $12)
		ORDER BY s.last_activity_at `+dir+`, s.id `+dir+` LIMIT $8`,
		in.Agent, string(in.State), in.RootOnly, in.Archived, since, afterAt, afterID, limit+1, scope.All, scope.IDs, after, pin)
	if err != nil {
		return ops.List[contract.Session]{}, err
	}
	out := ops.List[contract.Session]{}
	for i, r := range rows {
		if i == limit {
			last := rows[limit-1]
			out.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(last.LastActivityAt.Format(time.RFC3339Nano) + "|" + last.ID))
			break
		}
		out.Items = append(out.Items, s.toSession(r))
	}
	return out, nil
}

// maxTreeRows bounds the tree: the most recently active sessions.
const maxTreeRows = 2000

// SessionTree implements contract.Sessions.
func (s *Service) SessionTree(ctx context.Context, in contract.SessionTreeIn) (contract.SessionTree, error) {
	scope, err := lineage.Of(ctx, s.o.Pool, s.o.Reads, s.o.ProjectOf, s.o.CrossRead)
	if err != nil {
		return contract.SessionTree{}, err
	}
	pin, err := lineage.Project(ctx, s.o.Pool, s.o.ProjectOf, in.ProjectID)
	if err != nil {
		return contract.SessionTree{}, err
	}
	rows, err := store.Many[row](ctx, s.o.Pool, "SELECT "+rowCols+` FROM sessions s WHERE ($1 = '' OR s.agent = $1) AND ($3 OR s.id = ANY($4))
		AND ($6 = '' OR s.project_id = $6) AND (CASE WHEN cardinality($5::text[]) > 0 THEN s.root_session_id = ANY($5) ELSE NOT s.archived END)
		AND s.state <> 'deleted' ORDER BY s.last_activity_at DESC, s.id DESC LIMIT $2`,
		in.Agent, maxTreeRows, scope.All, scope.IDs, in.Roots, pin)
	if err != nil {
		return contract.SessionTree{}, err
	}
	subs, err := s.subagents(ctx, rows)
	if err != nil {
		return contract.SessionTree{}, err
	}
	byID := map[string]*contract.SessionNode{}
	order := make([]string, 0, len(rows))
	for _, r := range rows {
		n := contract.SessionNode{Session: s.toSession(r), Subagents: subs[r.ID]}
		if n.Subagents == nil {
			n.Subagents = []contract.Subagent{}
		}
		byID[r.ID] = &n
		order = append(order, r.ID)
	}
	var roots []string
	kids := map[string][]string{}
	for _, id := range order {
		if p := byID[id].ParentSessionID; p != "" && byID[p] != nil {
			kids[p] = append(kids[p], id)
		} else {
			roots = append(roots, id)
		}
	}
	var build func(id string) contract.SessionNode
	build = func(id string) contract.SessionNode {
		n := *byID[id]
		n.Children = nil
		for _, k := range kids[id] {
			n.Children = append(n.Children, build(k))
		}
		return n
	}
	groups := map[string]*contract.SessionGroup{}
	var keys []string
	for _, id := range roots {
		node := build(id)
		if in.Active && !hasActive(node) {
			continue
		}
		kind, key := "agent", node.Agent.Namespace+"/"+node.Agent.Name
		if node.Project != "" {
			kind, key = "project", node.Project
		}
		g := groups[kind+"|"+key]
		if g == nil {
			g = &contract.SessionGroup{Key: key, Kind: kind}
			groups[kind+"|"+key] = g
			keys = append(keys, kind+"|"+key)
		}
		g.Sessions = append(g.Sessions, node)
	}
	sort.Strings(keys)
	tree := contract.SessionTree{Groups: []contract.SessionGroup{}}
	for _, k := range keys {
		tree.Groups = append(tree.Groups, *groups[k])
	}
	return tree, nil
}

func hasActive(n contract.SessionNode) bool {
	if n.State != contract.SessionIdle {
		return true
	}
	for _, c := range n.Children {
		if hasActive(c) {
			return true
		}
	}
	return false
}

// subagents reads the subagents of sessions from the tool calls that start one.
func (s *Service) subagents(ctx context.Context, rows []row) (map[string][]contract.Subagent, error) {
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	type call struct {
		SessionID string             `db:"session_id"`
		At        time.Time          `db:"at"`
		Kind      string             `db:"kind"`
		Tool      *contract.ToolCall `db:"tool"`
	}
	calls, err := store.Many[call](ctx, s.o.Pool, `SELECT session_id, at, kind, tool FROM session_items WHERE session_id = ANY($1)
		AND kind IN ('tool_call', 'tool_result') AND tool->>'name' IN ('Task', 'Agent') ORDER BY session_id, seq`, ids)
	if err != nil {
		return nil, err
	}
	out := map[string][]contract.Subagent{}
	index := map[string]int{}
	for _, c := range calls {
		if c.Tool == nil {
			continue
		}
		key := c.SessionID + "|" + c.Tool.CallID
		if c.Kind == "tool_call" {
			name, _ := c.Tool.Input["description"].(string)
			if name == "" {
				name, _ = c.Tool.Input["subagent_type"].(string)
			}
			index[key] = len(out[c.SessionID])
			out[c.SessionID] = append(out[c.SessionID], contract.Subagent{ID: c.Tool.CallID, Name: s.o.Mask(name), State: "running", StartedAt: c.At})
		} else if i, ok := index[key]; ok {
			sub := &out[c.SessionID][i]
			end := c.At
			sub.State, sub.EndedAt = "done", &end
		}
	}
	return out, nil
}

// SessionGet implements contract.Sessions.
func (s *Service) SessionGet(ctx context.Context, in contract.SessionIDIn) (contract.Session, error) {
	r, err := s.readable(ctx, in.ID)
	if err != nil {
		return contract.Session{}, err
	}
	out := s.toSession(r)
	out.Rooms, err = roomsOf(ctx, s.o.Pool, r.ID)
	return out, err
}

func (s *Service) SessionScope(ctx context.Context, id string) (string, string, error) {
	r, err := getRow(ctx, s.o.Pool, id)
	if e, _ := ops.FromError(err); e != nil && e.Code == ops.CodeNotFound {
		var agent string
		var project *string
		qerr := s.o.Pool.QueryRow(ctx, "SELECT agent, project_id FROM runs WHERE session_id = $1 ORDER BY id DESC LIMIT 1", id).Scan(&agent, &project)
		switch {
		case qerr == nil:
			r, err = row{Agent: agent}, nil
			if project != nil {
				r.ProjectID = *project
			}
		case !errors.Is(qerr, pgx.ErrNoRows):
			return "", "", qerr
		}
	}
	if err != nil {
		return "", "", err
	}
	if r.ProjectID == "" && s.o.ProjectOf != nil {
		return r.Agent, s.o.ProjectOf(r.Agent), nil
	}
	return r.Agent, r.ProjectID, nil
}

// readable is the session when the actor may read it; the others are not found.
func (s *Service) readable(ctx context.Context, id string) (row, error) {
	scope, err := lineage.Of(ctx, s.o.Pool, s.o.Reads, s.o.ProjectOf, s.o.CrossRead)
	if err != nil {
		return row{}, err
	}
	if !scope.Has(id) {
		return row{}, ops.NotFound("session not found")
	}
	r, err := getRow(ctx, s.o.Pool, id)
	if err != nil {
		return r, err
	}
	pin, err := lineage.ReadProject(ctx, s.o.Pool, s.o.ProjectOf, s.o.CrossRead, "")
	if err != nil {
		return row{}, err
	}
	if pin != "" && r.ProjectID != pin {
		return row{}, ops.NotFound("session not found")
	}
	return r, nil
}

// ---- items ----

const maxWait = 30 * time.Second

// SessionItems implements contract.Sessions. With wait it long polls for a new item.
func (s *Service) SessionItems(ctx context.Context, in contract.SessionItemsIn) (ops.List[contract.Item], error) {
	var after, before int64
	for _, f := range []struct {
		v   string
		dst *int64
	}{{in.After, &after}, {in.Before, &before}} {
		if f.v == "" {
			continue
		}
		n, err := strconv.ParseInt(f.v, 10, 64)
		if err != nil || n < 0 {
			return ops.List[contract.Item]{}, ops.Invalid("after and before must be a seq")
		}
		*f.dst = n
	}
	modes := 0
	for _, set := range []bool{in.After != "", in.Before != "", in.Tail} {
		if set {
			modes++
		}
	}
	if modes > 1 || (in.Wait != "" && (in.Before != "" || in.Tail)) {
		return ops.List[contract.Item]{}, ops.Invalid("use at most one of after, before and tail; wait only with after or alone")
	}
	var wait time.Duration
	if in.Wait != "" {
		d, err := time.ParseDuration(in.Wait)
		if err != nil || d < 0 {
			return ops.List[contract.Item]{}, ops.Invalid("wait must be a duration such as 20s")
		}
		wait = min(d, maxWait)
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	if _, err := s.readable(ctx, in.ID); err != nil {
		return ops.List[contract.Item]{}, err
	}
	if err := s.fetchHistory(ctx, in.ID); err != nil && !errors.Is(err, errKagentAway) {
		return ops.List[contract.Item]{}, err
	}
	deadline := time.Now().Add(wait)
	for {
		changed := s.o.Hub.Changed()
		if _, err := s.readable(ctx, in.ID); err != nil {
			return ops.List[contract.Item]{}, err
		}
		q := "SELECT " + itemCols + " FROM session_items WHERE session_id = $1 AND seq > $2 ORDER BY seq LIMIT $3"
		arg := after
		if in.Before != "" || in.Tail {
			q = "SELECT * FROM (SELECT " + itemCols + " FROM session_items WHERE session_id = $1 AND seq < $2 ORDER BY seq DESC LIMIT $3) t ORDER BY seq"
			arg = before
			if in.Tail {
				arg = math.MaxInt64
			}
		}
		rows, err := store.Many[itemRow](ctx, s.o.Pool, q, in.ID, arg, limit)
		if err != nil {
			return ops.List[contract.Item]{}, err
		}
		if len(rows) > 0 || time.Until(deadline) <= 0 {
			out := ops.List[contract.Item]{NextCursor: in.After}
			if in.After == "" {
				out.NextCursor = "0"
			}
			for _, r := range rows {
				out.Items = append(out.Items, s.toItem(r))
				out.NextCursor = strconv.FormatInt(r.Seq, 10)
			}
			return out, nil
		}
		if !s.o.Hub.Wait(ctx, changed, time.Until(deadline)) && ctx.Err() != nil {
			return ops.List[contract.Item]{}, ctx.Err()
		}
	}
}

// ---- writes ----

func (s *Service) change(ctx context.Context, id string, f func(pgx.Tx, row) error) (contract.Session, error) {
	var out row
	err := store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		r, err := store.One[row](ctx, tx, "SELECT "+rowCols+" FROM sessions s WHERE s.id = $1 FOR UPDATE OF s", id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ops.NotFound("session not found")
		}
		if err != nil {
			return err
		}
		if err := f(tx, r); err != nil {
			return err
		}
		if out, err = getRow(ctx, tx, id); err != nil {
			return err
		}
		return s.emit(ctx, tx, "session.updated", out, store.ActorFrom(ctx))
	})
	if err != nil {
		return contract.Session{}, err
	}
	notify(ctx, s.o.Pool, id)
	return s.toSession(out), nil
}

// SessionArchive implements contract.Sessions.
func (s *Service) SessionArchive(ctx context.Context, in contract.SessionArchiveIn) (contract.Session, error) {
	return s.change(ctx, in.ID, func(tx pgx.Tx, _ row) error {
		_, err := tx.Exec(ctx, "UPDATE sessions SET archived = $2, updated_at = now() WHERE id = $1", in.ID, in.Archived)
		return err
	})
}

func (s *Service) ArchiveIdle(ctx context.Context, olderThan time.Duration) (int, error) {
	cutoff := time.Now().Add(-olderThan)
	var archived []string
	err := store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		lockedRows, err := tx.Query(ctx, `WITH locked AS (
				SELECT id, root_session_id FROM sessions WHERE root_session_id IN (
					SELECT root_session_id FROM sessions WHERE state <> 'deleted' GROUP BY root_session_id
					HAVING max(last_activity_at) < $1 AND bool_or(NOT archived))
				ORDER BY id FOR UPDATE SKIP LOCKED)
			SELECT l.root_session_id FROM locked l GROUP BY l.root_session_id
			HAVING count(*) = (SELECT count(*) FROM sessions t WHERE t.root_session_id = l.root_session_id)`, cutoff)
		if err != nil {
			return err
		}
		roots, err := pgx.CollectRows(lockedRows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `UPDATE sessions s SET archived = true, updated_at = now()
			WHERE NOT s.archived AND s.state <> 'deleted' AND s.root_session_id = ANY($2) AND s.root_session_id IN (
				SELECT root_session_id FROM sessions WHERE state <> 'deleted' GROUP BY root_session_id
				HAVING max(last_activity_at) < $1 AND NOT bool_or(state IN ('working', 'waiting_input', 'waiting_approval')))
			AND NOT EXISTS (SELECT 1 FROM runs r JOIN sessions m ON m.root_session_id = s.root_session_id
				AND (r.session_id = m.id OR r.continue_session_id = m.id OR r.parent_session_id = m.id)
				WHERE r.state IN `+unfinishedRun+`)
			RETURNING s.id`, cutoff, roots)
		if err != nil {
			return err
		}
		archived, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range archived {
			r, err := getRow(ctx, tx, id)
			if err != nil {
				return err
			}
			if err := s.emit(ctx, tx, "session.updated", r, watcherActor); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, id := range archived {
		notify(ctx, s.o.Pool, id)
	}
	return len(archived), nil
}

func (s *Service) unarchiveTree(ctx context.Context, tx pgx.Tx, id string) error {
	rows, err := tx.Query(ctx, `UPDATE sessions SET archived = false, updated_at = now()
		WHERE archived AND root_session_id = (SELECT root_session_id FROM sessions WHERE id = $1) RETURNING id`, id)
	if err != nil {
		return err
	}
	back, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, b := range back {
		r, err := getRow(ctx, tx, b)
		if err != nil {
			return err
		}
		if err := s.emit(ctx, tx, "session.updated", r, watcherActor); err != nil {
			return err
		}
	}
	return nil
}

// SessionRename implements contract.Sessions.
func (s *Service) SessionRename(ctx context.Context, in contract.SessionRenameIn) (contract.Session, error) {
	if _, err := getRow(ctx, s.o.Pool, in.ID); err != nil {
		return contract.Session{}, err
	}
	if _, err := s.o.Kagent.RenameSession(ctx, in.ID, in.Name); err != nil && !errors.Is(err, kagent.ErrSessionGone) {
		return contract.Session{}, kagentErr(err)
	}
	return s.change(ctx, in.ID, func(tx pgx.Tx, _ row) error {
		_, err := tx.Exec(ctx, "UPDATE sessions SET name = $2, updated_at = now() WHERE id = $1", in.ID, s.o.Mask(in.Name))
		return err
	})
}

const (
	startedRuns   = "'starting', 'running', 'waiting_approval', 'waiting_input', 'recovering'"
	activeRun     = "(" + startedRuns + ")"
	unfinishedRun = "('held', 'queued', " + startedRuns + ")"
)

// activeRunOf is the run that holds the session, 0 when none does.
func (s *Service) activeRunOf(ctx context.Context, db store.DB, session string) (int64, error) {
	var id int64
	err := db.QueryRow(ctx, "SELECT id FROM runs WHERE session_id = $1 AND state IN "+activeRun+" ORDER BY id DESC LIMIT 1", session).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// subtree lists a session and everything below it, the session first.
func (s *Service) subtree(ctx context.Context, id string) ([]string, error) {
	rows, err := store.Many[struct {
		ID string `db:"id"`
	}](ctx, s.o.Pool, `WITH RECURSIVE t AS (SELECT id, 0 AS depth FROM sessions WHERE id = $1
		UNION ALL SELECT s.id, t.depth + 1 FROM sessions s JOIN t ON s.parent_session_id = t.id)
		SELECT id FROM t ORDER BY depth, id`, id)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out, nil
}

// SessionInterrupt implements contract.Sessions: it cancels the run that holds a session, which stops
// the session and frees its slot, or the open turns of a session no run holds.
func (s *Service) SessionInterrupt(ctx context.Context, in contract.SessionInterruptIn) (contract.SessionInterruptOut, error) {
	if _, err := getRow(ctx, s.o.Pool, in.ID); err != nil {
		return contract.SessionInterruptOut{}, err
	}
	ids := []string{in.ID}
	if in.IncludeChildren {
		var err error
		if ids, err = s.subtree(ctx, in.ID); err != nil {
			return contract.SessionInterruptOut{}, err
		}
	}
	out := contract.SessionInterruptOut{Stopped: []string{}}
	for _, id := range ids {
		if _, err := s.o.Queue.Clear(ctx, store.ActorFrom(ctx), queue.ClearFilter{States: []queue.State{queue.StateHeld, queue.StateQueued}, SessionID: id}); err != nil {
			return out, err
		}
		run, err := s.activeRunOf(ctx, s.o.Pool, id)
		if err != nil {
			return out, err
		}
		if run != 0 {
			if _, err := s.o.Queue.Cancel(ctx, store.ActorFrom(ctx), run); err != nil && !errors.Is(err, queue.ErrConflict) {
				return out, err
			}
			out.Stopped = append(out.Stopped, id)
			continue
		}
		n, err := s.o.Kagent.CancelOpenTurns(ctx, id)
		if err != nil {
			return out, kagentErr(err)
		}
		if n > 0 {
			out.Stopped = append(out.Stopped, id)
		}
	}
	return out, nil
}

// sendKey is the idempotency id of a send with a key, for its queued run and its inbox row alike.
func sendKey(actor ops.Actor, session, key string) string {
	return "send:" + actor.Subject + ":" + session + ":" + key
}

// send queues a message for a session as a run of its own that continues it.
func (s *Service) send(ctx context.Context, r row, text, key, title string) (contract.SessionSendOut, error) {
	actor, _ := ops.ActorFrom(ctx)
	res, err := s.o.Queue.Enqueue(ctx, store.ActorOf(actor), sendInput(actor, r, text, key, title))
	return sendResult(res, err, text)
}

// sendTx is send inside the transaction of the caller. The run is not visible until the caller commits;
// the caller then calls Queue.Notify.
func (s *Service) sendTx(ctx context.Context, tx pgx.Tx, r row, text, key, title string) (contract.SessionSendOut, error) {
	actor, _ := ops.ActorFrom(ctx)
	res, err := s.o.Queue.EnqueueTx(ctx, tx, store.ActorOf(actor), sendInput(actor, r, text, key, title))
	return sendResult(res, err, text)
}

func sendInput(actor ops.Actor, r row, text, key, title string) queue.EnqueueInput {
	stored := ""
	if key != "" {
		stored = sendKey(actor, r.ID, key)
	}
	return queue.EnqueueInput{
		IdempotencyKey: stored, Title: title, Agent: r.Agent, Source: string(contract.SourceSession), SourceRef: actor.Subject,
		GroupKey: "session:" + r.ID, Prompt: text, Project: r.Project, ProjectID: r.ProjectID, ContinueSessionID: r.ID, Hold: &queue.HoldPolicy{},
	}
}

func sendResult(res queue.EnqueueResult, err error, text string) (contract.SessionSendOut, error) {
	if err != nil {
		return contract.SessionSendOut{}, err
	}
	if res.Duplicate && !strings.HasPrefix(text, res.Run.Prompt) {
		return contract.SessionSendOut{}, ops.Conflict("this idempotency_key was used before with another message", nil)
	}
	return contract.SessionSendOut{Disposition: contract.QueuedSend, RunID: itoa(res.Run.ID)}, nil
}

func (s *Service) canWrite(ctx context.Context, project string) error {
	a, ok := ops.ActorFrom(ctx)
	if !ok || a.Kind != ops.ActorAgent || s.o.ProjectOf == nil || s.o.ProjectOf(signin.AgentOf(a)) != config.GlobalProject {
		return nil
	}
	if s.o.CanWrite == nil || !s.o.CanWrite(signin.AgentOf(a), project) {
		return ops.Forbidden("%s holds no write grant on the project %s", signin.AgentOf(a), project)
	}
	return nil
}

// SessionSend implements contract.Sessions. A running session whose harness polls the inbox gets the
// message into its live turn first ("delivered", when the harness acks in time); every other message,
// and one the harness did not take, goes through the queue, so the limits
// and the slots hold for it.
func (s *Service) SessionSend(ctx context.Context, in contract.SessionSendIn) (contract.SessionSendOut, error) {
	if cross, err := lineage.CrossReads(ctx, s.o.Pool, s.o.CrossRead); err != nil {
		return contract.SessionSendOut{}, err
	} else if cross {
		return contract.SessionSendOut{}, ops.Forbidden("a session that reads every project starts and sends nothing")
	}
	r, err := s.readable(ctx, in.ID)
	if err != nil {
		return contract.SessionSendOut{}, err
	}
	if r.State == string(contract.SessionDeleted) {
		return contract.SessionSendOut{}, ops.Conflict("the session is deleted", nil)
	}
	if err := s.canWrite(ctx, r.ProjectID); err != nil {
		return contract.SessionSendOut{}, err
	}
	if strings.TrimSpace(in.Text) == "" {
		return contract.SessionSendOut{}, ops.Invalid("text must not be empty")
	}
	title := "Message to " + s.o.Mask(r.Name)
	if r.Name == "" {
		title = "Message to session " + r.ID
	}
	lane, err := inboxLane(in.Lane)
	if err != nil {
		return contract.SessionSendOut{}, err
	}
	if in.IdempotencyKey != "" {
		// A key used before is answered from what that call left, on whichever path it took.
		return s.sendKeyed(ctx, r, in, lane, title)
	}
	if out, handled, err := s.sendLive(ctx, r, in, lane); err != nil || handled {
		return out, err
	}
	return s.send(ctx, r, in.Text, in.IdempotencyKey, title)
}

// SessionRecover implements contract.Sessions: it reverts the crashed runtime and continues the
// session with the message that tells the agent what happened.
func (s *Service) SessionRecover(ctx context.Context, in contract.SessionIDIn) (contract.Session, error) {
	r, err := getRow(ctx, s.o.Pool, in.ID)
	if err != nil {
		return contract.Session{}, err
	}
	switch contract.SessionState(r.State) {
	case contract.SessionCrashed, contract.SessionStalled, contract.SessionFailed:
	default:
		return contract.Session{}, ops.Conflict(fmt.Sprintf("the session is %s, not crashed, stalled or failed", r.State), nil)
	}
	if run, err := s.activeRunOf(ctx, s.o.Pool, in.ID); err != nil {
		return contract.Session{}, err
	} else if run != 0 {
		return contract.Session{}, ops.Conflict(fmt.Sprintf("run %d is recovering the session already", run), nil)
	}
	if _, err := s.o.Kagent.RevertSession(ctx, in.ID); err != nil && !errors.Is(err, kagent.ErrSessionGone) {
		return contract.Session{}, kagentErr(err)
	}
	cause := queue.Cause(r.Cause)
	text := queue.ContinueMessage(queue.ContinueInfo{Cause: cause, Attempt: 1})
	if _, err := s.send(ctx, r, text, "", "Recover session "+r.ID); err != nil {
		return contract.Session{}, err
	}
	return s.change(ctx, in.ID, func(tx pgx.Tx, _ row) error {
		_, err := tx.Exec(ctx, "UPDATE sessions SET state = 'idle', cause = '', updated_at = now() WHERE id = $1", in.ID)
		return err
	})
}

// SessionDelete implements contract.Sessions.
func (s *Service) SessionDelete(ctx context.Context, in contract.SessionDeleteIn) (contract.Ack, error) {
	r, err := getRow(ctx, s.o.Pool, in.ID)
	if err != nil {
		return contract.Ack{}, err
	}
	run, err := s.activeRunOf(ctx, s.o.Pool, in.ID)
	if err != nil {
		return contract.Ack{}, err
	}
	busy := run != 0 || r.State == string(contract.SessionWorking) || r.State == string(contract.SessionWaitingInput) || r.State == string(contract.SessionWaitingApproval)
	if (busy || r.ChildCount > 0) && !in.Force {
		return contract.Ack{}, ops.Conflict("the session is working or has children: delete it with force", nil)
	}
	if run != 0 {
		if _, err := s.o.Queue.Cancel(ctx, store.ActorFrom(ctx), run); err != nil && !errors.Is(err, queue.ErrConflict) {
			return contract.Ack{}, err
		}
	}
	if err := s.o.Kagent.DeleteSession(ctx, in.ID, in.Force); err != nil && !errors.Is(err, kagent.ErrSessionGone) {
		return contract.Ack{}, kagentErr(err)
	}
	err = store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		// The sessions below become roots of their own trees.
		kids, err := store.Many[struct {
			ID string `db:"id"`
		}](ctx, tx, "SELECT id FROM sessions WHERE parent_session_id = $1", in.ID)
		if err != nil {
			return err
		}
		for _, k := range kids {
			if _, err := tx.Exec(ctx, `WITH RECURSIVE t AS (SELECT id FROM sessions WHERE id = $1
				UNION ALL SELECT s.id FROM sessions s JOIN t ON s.parent_session_id = t.id)
				UPDATE sessions SET root_session_id = $1 WHERE id IN (SELECT id FROM t)`, k.ID); err != nil {
				return err
			}
		}
		if err := s.emit(ctx, tx, "session.deleted", r, store.ActorFrom(ctx)); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "DELETE FROM sessions WHERE id = $1", in.ID)
		return err
	})
	if err != nil {
		return contract.Ack{}, err
	}
	notify(ctx, s.o.Pool, in.ID)
	return contract.Ack{OK: true}, nil
}

// ---- agents ----

// AgentList implements contract.Agents.
func (s *Service) AgentList(ctx context.Context, in contract.AgentListIn) (ops.List[contract.Agent], error) {
	infos, err := s.o.Capacity.Agents(ctx)
	if err != nil {
		return ops.List[contract.Agent]{}, kagentErr(err)
	}
	project, err := lineage.Project(ctx, s.o.Pool, s.o.ProjectOf, in.ProjectID)
	if err != nil {
		return ops.List[contract.Agent]{}, err
	}
	if a, ok := ops.ActorFrom(ctx); ok && a.Kind == ops.ActorAgent && project == config.GlobalProject {
		project = ""
	}
	if project != "" && s.o.ProjectOf != nil {
		infos = slices.DeleteFunc(infos, func(i kagent.AgentInfo) bool { return s.o.ProjectOf(i.Ref.String()) != project })
	}
	sort.Slice(infos, func(i, j int) bool { return infos[i].Ref.String() < infos[j].Ref.String() })
	from, err := offsetCursor(in.Cursor)
	if err != nil {
		return ops.List[contract.Agent]{}, err
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	out := ops.List[contract.Agent]{}
	for i := from; i < len(infos) && i < from+limit; i++ {
		a, err := s.agent(ctx, infos[i])
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, a)
	}
	if from+limit < len(infos) {
		out.NextCursor = nextOffset(from + limit)
	}
	return out, nil
}

func (s *Service) agent(ctx context.Context, info kagent.AgentInfo) (contract.Agent, error) {
	a := contract.Agent{Namespace: info.Ref.Namespace, Name: info.Ref.Name, Ready: info.Startable(), Harness: info.Harness, Model: info.Model,
		Pool: s.o.Capacity.PoolOf(ctx, info.Ref), Warnings: []string{}}
	for _, w := range info.Warnings {
		a.Warnings = append(a.Warnings, s.o.Mask(w))
	}
	if !a.Ready {
		a.Reason = s.o.Mask(info.Reason)
		if a.Reason == "" {
			a.Reason = "no revision of the agent has been prepared yet"
		}
	}
	name := info.Ref.String()
	err := s.o.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM sessions WHERE agent = $1 AND state IN ('working', 'waiting_input', 'waiting_approval') AND NOT archived)::int,
		(SELECT count(*) FROM runs WHERE agent = $1 AND state IN ('starting', 'running', 'waiting_approval', 'waiting_input', 'recovering'))::int,
		(SELECT count(*) FROM runs WHERE agent = $1 AND state IN ('queued', 'held'))::int`, name).Scan(&a.Live.Sessions, &a.Live.Running, &a.Live.Queued)
	return a, err
}
