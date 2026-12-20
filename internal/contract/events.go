package contract

import (
	"reflect"
	"time"
)

// Event is one entry of the event log and of the /events stream.
type Event struct {
	ID      string         `json:"id" jsonschema:"the durable cursor of the event"`
	Type    string         `json:"type" jsonschema:"event type, see events.json"`
	At      time.Time      `json:"at" jsonschema:"when it happened"`
	Subject Subject        `json:"subject" jsonschema:"what it is about"`
	Actor   *Actor         `json:"actor,omitempty" jsonschema:"who caused it, when a person or agent did"`
	Data    map[string]any `json:"data" jsonschema:"the payload; its shape depends on type, see events.json"`
}

// Reset is the payload of the reset event: the position is too old, reload and start again.
type Reset struct {
	Reason string `json:"reason" jsonschema:"cursor_too_old"`
}

// LoginSession is the payload of the session event: how long the login behind the
// stream lasts. It is not a kagent session. The stream never renews a login: a
// visible page renews it with GET /auth/session when less than min(30s, a quarter) is left.
type LoginSession struct {
	ExpiresIn int `json:"expires_in" jsonschema:"seconds the identity may still be used; 0 when there is no known end"`
}

// CloseReason says why the server ends a stream.
type CloseReason string

// The close reasons.
const (
	ClosePaused    CloseReason = "paused"
	CloseEnded     CloseReason = "ended"
	CloseForbidden CloseReason = "forbidden"
)

// StreamClose is the payload of the close event, sent before the server closes the stream.
type StreamClose struct {
	Reason CloseReason `json:"reason" jsonschema:"paused: nobody renewed the login in time or the identity provider is unreachable, reconnect when the page is visible; ended: the login is over, sign in; forbidden: access was removed, do not reconnect"`
}

// Resolved is the payload of an event that says something stopped needing a person.
type Resolved struct {
	ID string `json:"id" jsonschema:"id of the attention that was resolved"`
}

// SessionEnd is the payload of the end event of the session stream.
type SessionEnd struct {
	Reason string `json:"reason" jsonschema:"why the stream ended: closed, deleted or shutdown"`
}

// ResourceChange is the payload of resource.updated.
type ResourceChange struct {
	Resource ObjectRef `json:"resource" jsonschema:"the object that changed"`
	Version  string    `json:"version" jsonschema:"the new resourceVersion; empty after a delete"`
	Deleted  bool      `json:"deleted" jsonschema:"the object is gone"`
}

// EventDef describes one event type and the type of its payload.
type EventDef struct {
	Type    string
	Summary string
	Payload reflect.Type
}

func def[T any](typ, summary string) EventDef {
	return EventDef{Type: typ, Summary: summary, Payload: reflect.TypeFor[T]()}
}

// EventTypes are the types of /api/v1/events and event_list.
var EventTypes = []EventDef{
	def[Run]("run.created", "A run was created."),
	def[Run]("run.updated", "A run changed state or got a wait reason."),
	def[QueueState]("queue.updated", "The queue was paused, resumed or reordered."),
	def[Session]("session.created", "A session started."),
	def[Session]("session.updated", "A session changed."),
	def[Session]("session.deleted", "A session was deleted."),
	def[Approval]("approval.created", "An approval waits for a person."),
	def[Approval]("approval.decided", "An approval was decided or expired."),
	def[Change]("change.updated", "A change was proposed, got a new head, or moved state."),
	def[Delivery]("delivery.received", "A webhook delivery was received."),
	def[Webhook]("webhook.updated", "A webhook changed."),
	def[Schedule]("schedule.updated", "A schedule changed or fired."),
	def[ResourceChange]("resource.updated", "A Kubernetes object the console shows changed."),
	def[Health]("health.updated", "A component changed health."),
	def[AlertSettings]("alerts.updated", "The alert settings changed."),
	def[ProjectInfo]("project.created", "A console project was created."),
	def[ProjectInfo]("project.updated", "A console project changed."),
	def[ProjectInfo]("project.deleted", "A console project was deleted."),
	def[Attention]("attention.created", "Something waits for a person."),
	def[Resolved]("attention.resolved", "Something no longer waits for a person."),
}

// ControlEvents are sent on both streams, besides their own events.
var ControlEvents = []EventDef{
	def[LoginSession]("session", "The login lifetime, when the stream opens and after each renewal. Not a kagent session."),
	def[StreamClose]("close", "The server is about to close the stream, and why."),
	def[Reset]("reset", "The position is too old: reload a snapshot and start again."),
}

// SessionStreamEvents are the events of /api/v1/sessions/{id}/stream.
var SessionStreamEvents = []EventDef{
	def[Item]("item", "A stored transcript item; id is its seq."),
	def[Delta]("delta", "A streamed piece of an item that is not stored."),
	def[Session]("state", "The kagent session changed."),
	def[SessionEnd]("end", "The stream ended."),
}
