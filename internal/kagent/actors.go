package kagent

import (
	"context"
	"fmt"
	"strings"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
)

// ActorState is the lifecycle state of the substrate actor that runs a session.
type ActorState string

// The states of an actor.
const (
	ActorResuming   ActorState = "resuming"
	ActorRunning    ActorState = "running"
	ActorSuspending ActorState = "suspending"
	ActorSuspended  ActorState = "suspended"
	ActorCrashed    ActorState = "crashed"
	ActorDeleting   ActorState = "deleting"
	ActorReverting  ActorState = "reverting"
	ActorUnknown    ActorState = "unknown"
)

var actorStates = map[ateapi.ActorState]ActorState{
	ateapi.ActorState_ACTOR_STATE_RESUMING:   ActorResuming,
	ateapi.ActorState_ACTOR_STATE_RUNNING:    ActorRunning,
	ateapi.ActorState_ACTOR_STATE_SUSPENDING: ActorSuspending,
	ateapi.ActorState_ACTOR_STATE_SUSPENDED:  ActorSuspended,
	ateapi.ActorState_ACTOR_STATE_CRASHED:    ActorCrashed,
	ateapi.ActorState_ACTOR_STATE_DELETING:   ActorDeleting,
	ateapi.ActorState_ACTOR_STATE_REVERTING:  ActorReverting,
}

// WorkerRef is the worker that hosts an actor.
type WorkerRef struct {
	Name      string
	Namespace string
	Pool      string
	Pod       string
	Node      string
}

// ActorInfo is the substrate actor of a session.
type ActorInfo struct {
	Session   string
	Atespace  string
	Name      string
	UID       string
	State     ActorState
	CrashedAt time.Time
	// CrashMessage is why the actor crashed; set with CrashedAt while the state is crashed.
	CrashMessage string
	// Worker is where the actor runs; nil while it has no worker (suspended, crashed).
	Worker *WorkerRef
}

// ActorName is the name of the actor of a session, as kagent derives it.
func ActorName(session string) string { return "session-" + strings.ToLower(session) }

// ActorOfSession finds the substrate actor of a session in the actor inventory. atespace is the
// atespace of the agent's actor template; empty looks in every atespace kagent watches. It
// returns ErrSessionGone when there is no such actor, and ErrUnavailable when kagent says its
// answer is short (a missing actor cannot be told from an unread one).
func (c *Client) ActorOfSession(ctx context.Context, session, atespace string) (ActorInfo, error) {
	if err := checkSession(session); err != nil {
		return ActorInfo{}, err
	}
	name := ActorName(session)
	token := ""
	for page := 0; page < 10000; page++ {
		res, err := rpc(c, ctx, func(ctx context.Context) (*apiv1.ListSubstrateActorsResponse, error) {
			return c.system.ListSubstrateActors(ctx, &apiv1.ListSubstrateActorsRequest{Atespace: atespace, Page: &apiv1.PageRequest{Limit: 100, PageToken: token}})
		})
		if err != nil {
			return ActorInfo{}, err
		}
		if res.GetAteApiError() != "" {
			return ActorInfo{}, fmt.Errorf("%w: %s", ErrUnavailable, res.GetAteApiError())
		}
		for _, a := range res.GetActors() {
			if a.GetMetadata().GetName() == name {
				return toActor(session, a), nil
			}
		}
		if token = res.GetPage().GetNextPageToken(); token == "" {
			break
		}
	}
	return ActorInfo{}, fmt.Errorf("%w: no actor %s", ErrSessionGone, name)
}

func toActor(session string, a *ateapi.Actor) ActorInfo {
	st, ok := actorStates[a.GetStatus().GetState()]
	if !ok {
		st = ActorUnknown
	}
	out := ActorInfo{
		Session: session, Atespace: a.GetMetadata().GetAtespace(), Name: a.GetMetadata().GetName(), UID: a.GetMetadata().GetUid(), State: st,
	}
	if cr := a.GetStatus().GetCrash(); cr != nil {
		out.CrashMessage = cr.GetMessage()
		if cr.GetCrashTime() != nil {
			out.CrashedAt = cr.GetCrashTime().AsTime()
		}
	}
	if wa := a.GetStatus().GetWorkerAssignment(); wa != nil {
		out.Worker = &WorkerRef{
			Name: wa.GetWorker().GetName(), Namespace: wa.GetWorkerNamespace(), Pool: wa.GetWorkerPool(), Pod: wa.GetWorkerPod(), Node: wa.GetNodeName(),
		}
	}
	return out
}
