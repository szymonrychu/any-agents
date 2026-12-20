package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// Event is one server-sent event. ID is the durable cursor and is left empty for
// events that are not stored (the session stream's delta).
type Event struct {
	ID   string
	Name string
	Data []byte
}

// ErrCursorTooOld is returned by an EventSource when the cursor is older than
// what it keeps: the client is told to reload with a resync event.
var ErrCursorTooOld = errors.New("cursor too old")

// EventSource supplies the two streams. Each call returns the events after the
// cursor (empty means from now), then live ones, until ctx ends or it closes the
// channel. The channel is the source's to close.
type EventSource interface {
	Events(ctx context.Context, after, project string) (<-chan Event, error)
	SessionStream(ctx context.Context, sessionID, after string) (<-chan Event, error)
}

const (
	defaultHeartbeat = 15 * time.Second
	defaultSkew      = 30 * time.Second
)

// ErrEnded is returned by an IdentitySource when the login is over.
var ErrEnded = errors.New("login ended")

// Identity is who is behind a request and until when.
type Identity struct {
	Actor ops.Actor
	// ExpiresAt is when the identity stops being valid; zero means no known end.
	ExpiresAt time.Time
}

// IdentitySource reads the identity behind a request without renewing it: an
// open stream is not use, and only a request a person causes renews a login. It
// returns ErrEnded when the login is over, and any other error when it cannot
// tell (the identity provider is unreachable).
type IdentitySource interface {
	Peek(ctx context.Context, r *http.Request) (Identity, error)
}

// Close reasons, sent in the close event before the server ends a stream.
const (
	closePaused    = "paused"
	closeEnded     = "ended"
	closeForbidden = "forbidden"
)

// The paths of the two streams.
const (
	EventsPath        = Prefix + "/events"
	SessionStreamPath = Prefix + "/sessions/{id}/stream"
)

// MountStreams serves GET /api/v1/events and GET /api/v1/sessions/{id}/stream.
// Both announce the login lifetime in a session event when they open and after
// each renewal, and at the end of the identity (plus skew) ask o.Identity again
// and go on or send a close event and end.
func MountStreams(m *Mux, src EventSource, o Options) {
	hb, skew := o.Heartbeat, o.Skew
	if hb <= 0 {
		hb = defaultHeartbeat
	}
	if skew <= 0 {
		skew = defaultSkew
	}
	s := streamer{heartbeat: hb, skew: skew, identity: o.Identity}
	m.Handle(http.MethodGet, EventsPath, Authenticated(o.Auth, s.handler(func(r *http.Request, after string) (<-chan Event, error) {
		return src.Events(r.Context(), after, r.URL.Query().Get("project_id"))
	})))
	m.Handle(http.MethodGet, SessionStreamPath, Authenticated(o.Auth, s.handler(func(r *http.Request, after string) (<-chan Event, error) {
		return src.SessionStream(r.Context(), r.PathValue("id"), after)
	})))
}

type streamer struct {
	heartbeat, skew time.Duration
	identity        IdentitySource
}

func (s streamer) handler(open func(*http.Request, string) (<-chan Event, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if actor, _ := ops.ActorFrom(r.Context()); !actor.Allows(ops.Op{Role: ops.RoleViewer}) {
			writeError(w, ops.Forbidden("streams need the viewer role"))
			return
		}
		var id Identity
		if s.identity != nil {
			var err error
			if id, err = s.identity.Peek(r.Context(), r); err != nil {
				writeError(w, ops.Unauthenticated("the login is over or cannot be checked"))
				return
			}
		}
		after := r.Header.Get("Last-Event-ID")
		if after == "" {
			after = r.URL.Query().Get("after")
		}
		ch, err := open(r, after)
		tooOld := errors.Is(err, ErrCursorTooOld)
		if err != nil && !tooOld {
			writeError(w, err)
			return
		}
		out := &sink{w: w, rc: http.NewResponseController(w), timeout: writeTimeoutFactor * s.heartbeat}
		h := w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		if tooOld {
			out.event(Event{Name: "reset", Data: []byte(`{"reason":"cursor_too_old"}`)})
			out.flush()
			return
		}
		announce := func() {
			out.event(Event{Name: "session", Data: fmt.Appendf(nil, `{"expires_in":%d}`, expiresIn(id.ExpiresAt))})
		}
		announce()
		out.flush()

		tick := time.NewTicker(s.heartbeat)
		defer tick.Stop()
		expiry := time.NewTimer(time.Hour)
		defer expiry.Stop()
		arm := func() {
			expiry.Stop()
			if !id.ExpiresAt.IsZero() {
				expiry.Reset(max(0, time.Until(id.ExpiresAt)+s.skew))
			}
		}
		arm()
		closeWith := func(reason string) {
			out.event(Event{Name: "close", Data: []byte(`{"reason":"` + reason + `"}`)})
			out.flush()
		}
		for {
			select {
			case <-r.Context().Done():
				return
			case <-tick.C:
				out.comment("heartbeat")
			case <-expiry.C:
				next, err := s.identity.Peek(r.Context(), r)
				switch {
				case errors.Is(err, ErrEnded):
					closeWith(closeEnded)
					return
				case err != nil:
					closeWith(closePaused)
					return
				case !next.ExpiresAt.IsZero() && !next.ExpiresAt.After(id.ExpiresAt):
					closeWith(closePaused) // nobody renewed it
					return
				case !next.Actor.Allows(ops.Op{Role: ops.RoleViewer}):
					closeWith(closeForbidden)
					return
				}
				id = next
				announce()
				arm()
			case e, ok := <-ch:
				if !ok {
					return
				}
				out.event(e)
			}
			out.flush()
			if out.err != nil {
				return
			}
		}
	})
}

// expiresIn is the whole seconds left, rounded up; 0 when there is no known end.
func expiresIn(at time.Time) int {
	if at.IsZero() {
		return 0
	}
	return max(1, int(math.Ceil(time.Until(at).Seconds())))
}

// valid reports whether an event can be framed: a line break or NUL in its id
// or name would start a field of the sender's choosing.
func (e Event) valid() bool {
	return !strings.ContainsAny(e.ID, "\r\n\x00") && !strings.ContainsAny(e.Name, "\r\n\x00") && e.Name != ""
}

// lineBreak is every line ending an SSE parser accepts.
var lineBreak = regexp.MustCompile("\r\n|\r|\n")

// writeTimeoutFactor is how many heartbeats one write or flush may take: a
// client that has stopped reading is dropped instead of holding the handler.
const writeTimeoutFactor = 2

// sink writes frames with a deadline on every write and flush. The first error
// sticks, and the handler returns on it.
type sink struct {
	w       http.ResponseWriter
	rc      *http.ResponseController
	timeout time.Duration
	err     error
}

func (s *sink) arm() { _ = s.rc.SetWriteDeadline(time.Now().Add(s.timeout)) }

// event writes e; an event that cannot be framed safely is dropped.
func (s *sink) event(e Event) {
	if s.err != nil || !e.valid() {
		return
	}
	s.arm()
	_, s.err = io.WriteString(s.w, frame(e))
}

func (s *sink) comment(text string) {
	if s.err != nil {
		return
	}
	s.arm()
	_, s.err = io.WriteString(s.w, ": "+text+"\n\n")
}

func (s *sink) flush() {
	if s.err != nil {
		return
	}
	s.arm()
	s.err = s.rc.Flush()
}

func frame(e Event) string {
	var b strings.Builder
	if e.ID != "" {
		b.WriteString("id: " + e.ID + "\n")
	}
	b.WriteString("event: " + e.Name + "\n")
	for _, line := range lineBreak.Split(string(e.Data), -1) {
		b.WriteString("data: " + line + "\n")
	}
	b.WriteString("\n")
	return b.String()
}
