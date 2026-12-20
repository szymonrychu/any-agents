package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

// Options configure NewLog.
type Options struct {
	Pool *pgxpool.Pool
	Hub  *Hub
	// Rewrite turns a stored payload into the one shown; the queue writes its own types. An error
	// says that the event itself cannot be shown, and it is skipped; an error from something else it
	// had to ask goes through Transient, and the event is tried again.
	Rewrite func(context.Context, store.Event) (json.RawMessage, error)
	// Sessions reads a session and its items for the session stream.
	Sessions SessionReader
	// ProjectOf says which project an agent belongs to; AgentNamespace is where the agents of schedules and webhooks live.
	ProjectOf      func(agent string) string
	AgentNamespace string
}

// SessionReader is what the session stream needs of the sessions.
type SessionReader interface {
	SessionGet(ctx context.Context, in contract.SessionIDIn) (contract.Session, error)
	SessionItems(ctx context.Context, in contract.SessionItemsIn) (ops.List[contract.Item], error)
}

// Log serves the event log: the global SSE stream, the session stream and event_list.
type Log struct{ o Options }

var _ httpapi.EventSource = (*Log)(nil)

// NewLog returns the log. All options are required.
func NewLog(o Options) *Log {
	if o.Pool == nil || o.Hub == nil || o.Rewrite == nil || o.Sessions == nil {
		panic("events: Pool, Hub, Rewrite and Sessions are required")
	}
	return &Log{o: o}
}

var errTransient = errors.New("events: not now")

// Transient marks an error of a Rewrite that says nothing about the event: a database or kagent that
// did not answer.
func Transient(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", errTransient, err)
}

// IsTransient reports whether the same event can work later. What the database or a context says is
// never about the event, marked or not.
func IsTransient(err error) bool {
	_, pg := errors.AsType[*pgconn.PgError](err)
	_, conn := errors.AsType[*pgconn.ConnectError](err)
	return pg || conn || errors.Is(err, errTransient) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// retryPause is the pause of a stream before it tries again what failed for a transient reason.
const retryPause = time.Second

// again logs why a stream stands still and waits the pause; false says that the stream is over.
func again(ctx context.Context, what string, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	slog.Warn("events: "+what+", trying again", "err", err)
	select {
	case <-ctx.Done():
		return false
	case <-time.After(retryPause):
		return true
	}
}

var rewriteErrors atomic.Int64

// RewriteErrors counts the events that were skipped because their payload could not be shown.
func RewriteErrors() int64 { return rewriteErrors.Load() }

// skipped records an event that cannot be shown. One bad row must not make every client reconnect
// to the same place for ever.
func skipped(e store.Event, err error) {
	rewriteErrors.Add(1)
	slog.Error("events: skipping an event whose payload cannot be shown", "id", e.ID, "type", e.Type, "err", err)
}

const (
	batch = 200
	// MaxWait is the longest event_list and session_items hold a request open.
	MaxWait = 30 * time.Second
)

func parseCursor(after string) (int64, error) {
	n, err := strconv.ParseInt(after, 10, 64)
	if err != nil || n < 0 {
		return 0, ops.Invalid("after must be a cursor from next_cursor or the id of an event")
	}
	return n, nil
}

// tooOld is true when events after the cursor were removed by retention.
func (l *Log) tooOld(ctx context.Context, after int64) (bool, error) {
	var through int64
	if err := l.o.Pool.QueryRow(ctx, "SELECT through FROM event_floor").Scan(&through); err != nil {
		return false, err
	}
	return after < through, nil
}

func (l *Log) newest(ctx context.Context) (int64, error) {
	var id int64
	err := l.o.Pool.QueryRow(ctx, "SELECT coalesce(max(id), 0) FROM events").Scan(&id)
	return id, err
}

// logged is an event of the log; bad is set when its row cannot be read into one.
type logged struct {
	store.Event
	bad error
}

func (l *Log) page(ctx context.Context, after int64, topics []string, limit int) ([]logged, error) {
	if topics == nil {
		topics = []string{} // a NULL array would filter everything out
	}
	rows, err := l.o.Pool.Query(ctx, `SELECT id, type, at, subject_kind, subject_id, actor, data FROM events
		WHERE id > $1 AND (cardinality($2::text[]) = 0 OR type = ANY($2)) ORDER BY id LIMIT $3`, after, topics, limit)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	defer rows.Close()
	var out []logged
	for rows.Next() {
		var e logged
		var actor []byte
		if err := rows.Scan(&e.ID, &e.Type, &e.At, &e.Subject.Kind, &e.Subject.ID, &actor, &e.Data); err != nil {
			return nil, err
		}
		if actor != nil {
			e.Actor = new(store.Actor)
			if err := json.Unmarshal(actor, e.Actor); err != nil {
				e.bad = fmt.Errorf("actor: %w", err)
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Events implements httpapi.EventSource: the events after the cursor, then live ones. An empty
// cursor starts at now.
func (l *Log) Events(ctx context.Context, after, project string) (<-chan httpapi.Event, error) {
	var cur int64
	var err error
	if after == "" {
		cur, err = l.newest(ctx)
	} else if cur, err = parseCursor(after); err == nil {
		var old bool
		if old, err = l.tooOld(ctx, cur); old {
			return nil, httpapi.ErrCursorTooOld
		}
	}
	if err != nil {
		return nil, err
	}
	out := make(chan httpapi.Event)
	go func() {
		defer close(out)
		for ctx.Err() == nil {
			changed := l.o.Hub.Changed()
			events, err := l.page(ctx, cur, nil, batch)
			if err != nil {
				if !again(ctx, "the log cannot be read", err) {
					return
				}
				continue
			}
			for _, e := range events {
				ok, err := l.belongs(ctx, e.Event, project)
				for err != nil && IsTransient(err) {
					if !again(ctx, "an event cannot be placed now", err) {
						return
					}
					ok, err = l.belongs(ctx, e.Event, project)
				}
				if err != nil || !ok {
					cur = e.ID
					continue
				}
				data, err := l.show(ctx, e)
				for err != nil && IsTransient(err) {
					if !again(ctx, "an event cannot be shown now", err) {
						return
					}
					data, err = l.show(ctx, e)
				}
				cur = e.ID
				if err != nil {
					skipped(e.Event, err)
					continue
				}
				select {
				case out <- httpapi.Event{ID: strconv.FormatInt(e.ID, 10), Name: e.Type, Data: data}:
				case <-ctx.Done():
					return
				}
			}
			if len(events) < batch {
				l.o.Hub.Wait(ctx, changed, time.Hour)
			}
		}
	}()
	return out, nil
}

// show is the payload of an event as it is shown.
func (l *Log) show(ctx context.Context, e logged) (json.RawMessage, error) {
	if e.bad != nil {
		return nil, e.bad
	}
	return l.o.Rewrite(ctx, e.Event)
}

// SessionStream implements httpapi.EventSource for one session: item events with their seq as id,
// state events when the session changes, and an end event when it is deleted. With an empty cursor
// it starts with the state and the items from now on.
func (l *Log) SessionStream(ctx context.Context, id, after string) (<-chan httpapi.Event, error) {
	first, err := l.o.Sessions.SessionGet(ctx, contract.SessionIDIn{ID: id})
	if err != nil {
		return nil, err
	}
	seq := after
	if after == "" {
		if seq, err = l.lastSeq(ctx, id); err != nil {
			return nil, err
		}
	} else if _, err := parseCursor(after); err != nil {
		return nil, err
	}
	out := make(chan httpapi.Event)
	send := func(e httpapi.Event) bool {
		select {
		case out <- e:
			return true
		case <-ctx.Done():
			return false
		}
	}
	go func() {
		defer close(out)
		var shown []byte
		state := func(s contract.Session) bool {
			b, _ := json.Marshal(s)
			if string(b) == string(shown) {
				return true
			}
			shown = b
			return send(httpapi.Event{Name: "state", Data: b})
		}
		if !state(first) {
			return
		}
		for ctx.Err() == nil {
			changed := l.o.Hub.Changed()
			s, err := l.o.Sessions.SessionGet(ctx, contract.SessionIDIn{ID: id})
			var oe *ops.Error
			if errors.As(err, &oe) && oe.Code == ops.CodeNotFound {
				send(httpapi.Event{Name: "end", Data: []byte(`{"reason":"deleted"}`)})
				return
			}
			if err != nil {
				if !again(ctx, "a session cannot be read", err) {
					return
				}
				continue
			}
			items, err := l.o.Sessions.SessionItems(ctx, contract.SessionItemsIn{ID: id, After: seq, Limit: batch})
			if err != nil {
				if !again(ctx, "the items of a session cannot be read", err) {
					return
				}
				continue
			}
			for _, it := range items.Items {
				b, _ := json.Marshal(it)
				if !send(httpapi.Event{ID: strconv.FormatInt(it.Seq, 10), Name: "item", Data: b}) {
					return
				}
			}
			seq = items.NextCursor
			if !state(s) {
				return
			}
			if len(items.Items) < batch {
				l.o.Hub.Wait(ctx, changed, time.Hour)
			}
		}
	}()
	return out, nil
}

func (l *Log) lastSeq(ctx context.Context, id string) (string, error) {
	var n int64
	err := l.o.Pool.QueryRow(ctx, "SELECT coalesce(max(seq), 0) FROM session_items WHERE session_id = $1", id).Scan(&n)
	return strconv.FormatInt(n, 10), err
}

// List implements event_list. With wait it holds the request until an event arrives or the time ends.
func (l *Log) List(ctx context.Context, in contract.EventListIn) (ops.List[contract.Event], error) {
	var after int64
	if in.After != "" {
		var err error
		if after, err = parseCursor(in.After); err != nil {
			return ops.List[contract.Event]{}, err
		}
		old, err := l.tooOld(ctx, after)
		if err != nil {
			return ops.List[contract.Event]{}, err
		}
		if old {
			return ops.List[contract.Event]{}, ops.Conflict("cursor_too_old: the events after this cursor were removed, start again without after", nil)
		}
	}
	var wait time.Duration
	if in.Wait != "" {
		d, err := time.ParseDuration(in.Wait)
		if err != nil || d < 0 {
			return ops.List[contract.Event]{}, ops.Invalid("wait must be a duration such as 20s")
		}
		wait = min(d, MaxWait)
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	deadline := time.Now().Add(wait)
	for {
		changed := l.o.Hub.Changed()
		events, err := l.page(ctx, after, in.Topics, limit)
		if err != nil {
			return ops.List[contract.Event]{}, err
		}
		if len(events) > 0 || time.Until(deadline) <= 0 {
			out := ops.List[contract.Event]{NextCursor: in.After}
			for _, e := range events {
				ok, err := l.belongs(ctx, e.Event, in.ProjectID)
				if err != nil {
					if ctx.Err() == nil && len(out.Items) > 0 {
						return out, nil
					}
					return ops.List[contract.Event]{}, err
				}
				if !ok {
					out.NextCursor = strconv.FormatInt(e.ID, 10)
					continue
				}
				ev, err := l.contractEvent(ctx, e)
				if err != nil && IsTransient(err) {
					if ctx.Err() == nil && len(out.Items) > 0 {
						return out, nil // what was read so far; the next call starts at this event
					}
					return ops.List[contract.Event]{}, err
				}
				out.NextCursor = strconv.FormatInt(e.ID, 10)
				if err != nil {
					skipped(e.Event, err)
					continue
				}
				out.Items = append(out.Items, ev)
			}
			if len(out.Items) == 0 && len(events) > 0 && time.Until(deadline) > 0 {
				after = events[len(events)-1].ID // only skipped events: look further
				continue
			}
			return out, nil
		}
		if !l.o.Hub.Wait(ctx, changed, time.Until(deadline)) && ctx.Err() != nil {
			return ops.List[contract.Event]{}, ctx.Err()
		}
	}
}

func (l *Log) contractEvent(ctx context.Context, e logged) (contract.Event, error) {
	raw, err := l.show(ctx, e)
	if err != nil {
		return contract.Event{}, err
	}
	data := map[string]any{}
	if err := json.Unmarshal(raw, &data); err != nil {
		return contract.Event{}, fmt.Errorf("event %d: %w", e.ID, err)
	}
	ev := contract.Event{ID: strconv.FormatInt(e.ID, 10), Type: e.Type, At: e.At, Subject: contract.Subject{Kind: e.Subject.Kind, ID: e.Subject.ID}, Data: data}
	if e.Actor != nil {
		ev.Actor = &contract.Actor{Subject: e.Actor.Subject, Name: e.Actor.Name, Kind: ops.ActorKind(e.Actor.Kind)}
	}
	return ev, nil
}
