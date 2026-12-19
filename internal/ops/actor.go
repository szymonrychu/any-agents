package ops

import (
	"context"

	"github.com/szymonrychu/any-agents/internal/actorcred"
)

// Role is what an actor may do. Roles are ordered: admin > operator > viewer.
type Role string

// The roles. Agents have no role: they may call only AllowAgent operations.
const (
	RoleViewer   Role = "viewer"
	RoleOperator Role = "operator"
	RoleAdmin    Role = "admin"
)

func (r Role) rank() int {
	switch r {
	case RoleViewer:
		return 1
	case RoleOperator:
		return 2
	case RoleAdmin:
		return 3
	}
	return 0
}

// ActorKind says who is acting.
type ActorKind string

// The actor kinds.
const (
	ActorPerson ActorKind = "person"
	ActorHelper ActorKind = "helper"
	ActorAgent  ActorKind = "agent"
	ActorSystem ActorKind = "system"
)

// Via says through what the actor arrived.
type Via string

// The ways in.
const (
	ViaWeb      Via = "web"
	ViaMCP      Via = "mcp"
	ViaAPI      Via = "api"
	ViaWebhook  Via = "webhook"
	ViaSchedule Via = "schedule"
)

// Actor is who makes a call. It travels in the context.
type Actor struct {
	Subject string    `json:"subject" jsonschema:"stable id of the actor"`
	Name    string    `json:"name" jsonschema:"display name"`
	Kind    ActorKind `json:"kind" jsonschema:"person, helper, agent or system"`
	Via     Via       `json:"via" jsonschema:"web, mcp, api, webhook or schedule"`
	Client  string    `json:"client,omitempty" jsonschema:"the client program, when known"`
	Roles   []Role    `json:"-"`
	// Credential is the token the actor used for this call. It lives as long as the call and only the Matrix client reads it.
	Credential actorcred.Credential `json:"-"`
	// Access is the caller's access token, read only by internal/upstream.
	Access actorcred.Credential `json:"-"`
}

// Allows reports whether the actor may call the operation. An agent may call
// only AllowAgent operations; everyone else needs a role at least as high as
// the operation's.
func (a Actor) Allows(op Op) bool {
	if a.Kind == ActorAgent {
		return op.AllowAgent
	}
	for _, r := range a.Roles {
		if r.rank() >= op.Role.rank() {
			return true
		}
	}
	return false
}

type actorKey struct{}

// WithActor returns ctx carrying the actor.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFrom returns the actor of ctx.
func ActorFrom(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorKey{}).(Actor)
	return a, ok
}
