package store

import (
	"context"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// Actor is who did something, as stored in events and audit rows.
type Actor struct {
	Subject string `json:"subject"`
	Name    string `json:"name,omitempty"`
	Kind    string `json:"kind"` // person, helper, agent, system
	Via     string `json:"via,omitempty"`
	Client  string `json:"client,omitempty"`
}

// System is the actor of work the console does on its own.
var System = Actor{Subject: "system", Name: "console", Kind: "system"}

// ActorOf converts the actor of a call.
func ActorOf(a ops.Actor) Actor {
	return Actor{Subject: a.Subject, Name: a.Name, Kind: string(a.Kind), Via: string(a.Via), Client: a.Client}
}

// ActorFrom is the actor of the call in ctx, or System when the work has none.
func ActorFrom(ctx context.Context) Actor {
	if a, ok := ops.ActorFrom(ctx); ok {
		return ActorOf(a)
	}
	return System
}
