package kagent

import (
	"context"
	"fmt"
	"time"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
)

// RuntimeState is the lifecycle state of a session.
type RuntimeState string

// The runtime states of a session.
const (
	RuntimeCreating  RuntimeState = "creating"
	RuntimeReady     RuntimeState = "ready"
	RuntimeSuspended RuntimeState = "suspended"
	RuntimeFailed    RuntimeState = "failed"
	RuntimeDeleting  RuntimeState = "deleting"
	RuntimeDeleted   RuntimeState = "deleted"
	RuntimeUnknown   RuntimeState = "unknown"
)

var runtimeStates = map[apiv1.RuntimeState]RuntimeState{
	apiv1.RuntimeState_RUNTIME_STATE_CREATING:  RuntimeCreating,
	apiv1.RuntimeState_RUNTIME_STATE_READY:     RuntimeReady,
	apiv1.RuntimeState_RUNTIME_STATE_SUSPENDED: RuntimeSuspended,
	apiv1.RuntimeState_RUNTIME_STATE_FAILED:    RuntimeFailed,
	apiv1.RuntimeState_RUNTIME_STATE_DELETING:  RuntimeDeleting,
	apiv1.RuntimeState_RUNTIME_STATE_DELETED:   RuntimeDeleted,
}

// Session is a kagent session (an A2A context).
type Session struct {
	ID      string
	Creator string
	Name    string
	Agent   AgentRef
	State   RuntimeState
	// Operation is the lifecycle operation in progress ("create", "suspend", "resume", "delete",
	// "revert"), empty when none.
	Operation string
	// FailureReason and FailureMessage are set while the session is failed ("RuntimeCrashed").
	// FailureMessage is as kagent sent it and can hold a secret: it is not masked. Pass it through
	// transcript.Mask before it is stored, logged or shown.
	FailureReason  string
	FailureMessage string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

var operations = map[apiv1.RuntimeOperation]string{
	apiv1.RuntimeOperation_RUNTIME_OPERATION_CREATE:  "create",
	apiv1.RuntimeOperation_RUNTIME_OPERATION_SUSPEND: "suspend",
	apiv1.RuntimeOperation_RUNTIME_OPERATION_RESUME:  "resume",
	apiv1.RuntimeOperation_RUNTIME_OPERATION_DELETE:  "delete",
	apiv1.RuntimeOperation_RUNTIME_OPERATION_REVERT:  "revert",
}

func toSession(s *apiv1.Session) Session {
	st, ok := runtimeStates[s.GetState()]
	if !ok {
		st = RuntimeUnknown
	}
	out := Session{
		ID: s.GetId(), Creator: s.GetCreator(), Name: s.GetName(), State: st, Operation: operations[s.GetOperation()],
		Agent:          AgentRef{Namespace: s.GetAgent().GetRef().GetNamespace(), Name: s.GetAgent().GetRef().GetName()},
		FailureReason:  s.GetFailure().GetReason(),
		FailureMessage: s.GetFailure().GetMessage(),
	}
	if s.GetCreatedAt() != nil {
		out.CreatedAt = s.GetCreatedAt().AsTime()
	}
	if s.GetUpdatedAt() != nil {
		out.UpdatedAt = s.GetUpdatedAt().AsTime()
	}
	return out
}

// GetSession returns a session. ErrSessionGone when it does not exist (or expired).
func (c *Client) GetSession(ctx context.Context, session string) (Session, error) {
	if err := checkSession(session); err != nil {
		return Session{}, err
	}
	res, err := rpc(c, ctx, func(ctx context.Context) (*apiv1.GetSessionResponse, error) {
		return c.sessions.GetSession(ctx, &apiv1.GetSessionRequest{SessionId: session})
	})
	if err != nil {
		return Session{}, err
	}
	return toSession(res.GetSession()), nil
}

// RenameSession sets the display name of a session; an empty name clears it.
func (c *Client) RenameSession(ctx context.Context, session, name string) (Session, error) {
	if err := checkSession(session); err != nil {
		return Session{}, err
	}
	res, err := rpc(c, ctx, func(ctx context.Context) (*apiv1.UpdateSessionNameResponse, error) {
		return c.sessions.UpdateSessionName(ctx, &apiv1.UpdateSessionNameRequest{SessionId: session, Name: name})
	})
	if err != nil {
		return Session{}, err
	}
	return toSession(res.GetSession()), nil
}

// ListSessionsOptions selects a page of ListSessions.
type ListSessionsOptions struct {
	// Agent keeps the sessions of one agent; nil keeps all.
	Agent     *AgentRef
	PageToken string
	// Limit is the page size, 1 to 100; 0 means the server's default.
	Limit int
}

// SessionPage is a page of sessions.
type SessionPage struct {
	Sessions  []Session
	NextToken string
}

// ListSessions returns a page of the sessions of every creator.
func (c *Client) ListSessions(ctx context.Context, o ListSessionsOptions) (SessionPage, error) {
	if o.Limit < 0 || o.Limit > 100 {
		return SessionPage{}, fmt.Errorf("%w: page size must be 0 to 100", ErrInvalid)
	}
	req := &apiv1.ListSessionsRequest{AllCreators: true, Page: &apiv1.PageRequest{Limit: int32(o.Limit), PageToken: o.PageToken}}
	if o.Agent != nil {
		if err := o.Agent.validate(); err != nil {
			return SessionPage{}, err
		}
		req.Agent = &apiv1.ResourceReference{Namespace: o.Agent.Namespace, Name: o.Agent.Name}
	}
	res, err := rpc(c, ctx, func(ctx context.Context) (*apiv1.ListSessionsResponse, error) {
		return c.sessions.ListSessions(ctx, req)
	})
	if err != nil {
		return SessionPage{}, err
	}
	page := SessionPage{NextToken: res.GetPage().GetNextPageToken()}
	for _, s := range res.GetSessions() {
		page.Sessions = append(page.Sessions, toSession(s))
	}
	return page, nil
}

// DeleteSession deletes a session. Without force it fails with ErrInvalid while a turn runs;
// with force the turns are terminated. ErrSessionGone means nothing accessible is left, which a
// caller that only wants it gone can accept.
func (c *Client) DeleteSession(ctx context.Context, session string, force bool) error {
	if err := checkSession(session); err != nil {
		return err
	}
	_, err := rpc(c, ctx, func(ctx context.Context) (*apiv1.DeleteSessionResponse, error) {
		return c.sessions.DeleteSession(ctx, &apiv1.DeleteSessionRequest{SessionId: session, Force: force})
	})
	c.forget(session)
	return err
}
