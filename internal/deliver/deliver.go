// Package deliver is the operation through which the messages service sends into a session, for the ServiceAccounts
// of the setting: POST /sessions/{id}/messages calls SessionSend for a tenant that is the session's project, and
// GET /sessions/{id}/scope reads the agent and project of a session. POST /wake, for the WakeServiceAccounts, wakes an
// agent about a spec.
package deliver

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/forgecalls"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

// Audience is the audience of the tokens of the callers.
const Audience = brand.Name + "-deliver"

const maxBody = 256 << 10

const retryAfter = "60"

// Sender sends a message into a session.
type Sender interface {
	SessionSend(ctx context.Context, in contract.SessionSendIn) (contract.SessionSendOut, error)
}

// Waker resolves the wake of an agent about a spec.
type Waker interface {
	SpecWake(ctx context.Context, in contract.SpecWakeIn) (contract.SpecWakeOut, error)
}

type Scoper interface {
	SessionScope(ctx context.Context, id string) (agent, projectID string, err error)
}

// Options are the sessions, the reviewer of the tokens and the callers (namespace/name).
type Options struct {
	Sessions        Sender
	Scopes          Scoper
	Reviewer        forgecalls.Reviewer
	ServiceAccounts []string
	Waker           Waker
	// WakeServiceAccounts (namespace/name) may use POST /wake and nothing else.
	WakeServiceAccounts []string
}

type request struct {
	Tenant         string `json:"tenant"`
	Text           string `json:"text"`
	IdempotencyKey string `json:"idempotency_key"`
}

// Handler serves the operation; every other route is not found.
func Handler(o Options) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /sessions/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		account, refused := forgecalls.Authorize(r, o.Reviewer, o.ServiceAccounts)
		if refused != nil {
			write(w, refused.HTTPStatus(), ops.Envelope(refused))
			return
		}
		var in request
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil {
			e := ops.Invalid("the request must be {tenant, text, idempotency_key}")
			write(w, e.HTTPStatus(), ops.Envelope(e))
			return
		}
		if in.Tenant == "" {
			e := ops.Invalid("tenant is required")
			write(w, e.HTTPStatus(), ops.Envelope(e))
			return
		}
		_, project, err := o.Scopes.SessionScope(r.Context(), r.PathValue("id"))
		if err == nil && project != in.Tenant {
			err = ops.Forbidden("the session belongs to another project")
		}
		if err != nil {
			e, _ := ops.FromError(err)
			write(w, e.HTTPStatus(), ops.Envelope(e))
			return
		}
		as := ops.WithActor(r.Context(), ops.Actor{Subject: store.System.Subject, Name: account, Kind: ops.ActorSystem, Via: ops.ViaAPI})
		out, err := o.Sessions.SessionSend(as, contract.SessionSendIn{ID: r.PathValue("id"), Text: in.Text, IdempotencyKey: in.IdempotencyKey})
		if err != nil {
			e, _ := ops.FromError(err)
			write(w, e.HTTPStatus(), ops.Envelope(e))
			return
		}
		write(w, http.StatusOK, out)
	})
	mux.HandleFunc("POST /wake", func(w http.ResponseWriter, r *http.Request) {
		account, refused := forgecalls.Authorize(r, o.Reviewer, o.WakeServiceAccounts)
		if refused != nil {
			write(w, refused.HTTPStatus(), ops.Envelope(refused))
			return
		}
		var in contract.SpecWakeIn
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || in.Tenant == "" || in.Agent == "" || in.Group == "" || in.Text == "" || in.IdempotencyKey == "" {
			e := ops.Invalid("the request must be {tenant, agent, session?, group, text, idempotency_key}")
			write(w, e.HTTPStatus(), ops.Envelope(e))
			return
		}
		as := ops.WithActor(r.Context(), ops.Actor{Subject: store.System.Subject, Name: account, Kind: ops.ActorSystem, Via: ops.ViaAPI})
		out, err := o.Waker.SpecWake(as, in)
		if err != nil {
			e, _ := ops.FromError(err)
			if e.HTTPStatus() == http.StatusTooManyRequests {
				w.Header().Set("Retry-After", retryAfter)
			}
			write(w, e.HTTPStatus(), ops.Envelope(e))
			return
		}
		write(w, http.StatusOK, out)
	})
	mux.HandleFunc("GET /sessions/{id}/scope", func(w http.ResponseWriter, r *http.Request) {
		if _, refused := forgecalls.Authorize(r, o.Reviewer, o.ServiceAccounts); refused != nil {
			write(w, refused.HTTPStatus(), ops.Envelope(refused))
			return
		}
		agent, project, err := o.Scopes.SessionScope(r.Context(), r.PathValue("id"))
		if err != nil {
			e, _ := ops.FromError(err)
			write(w, e.HTTPStatus(), ops.Envelope(e))
			return
		}
		write(w, http.StatusOK, map[string]string{"agent": agent, "project_id": project})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		e := ops.NotFound("no such route %s %s", r.Method, r.URL.Path)
		write(w, http.StatusNotFound, ops.Envelope(e))
	})
	return mux
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
