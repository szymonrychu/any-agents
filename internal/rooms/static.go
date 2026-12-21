package rooms

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/store"
)

// Reasons of the conditions of a MessageChannel.
const (
	ReasonReady         = "Ready"
	ReasonNameHeld      = "NameHeld"
	ReasonTenantRefused = "TenantRefused"
	ReasonUnavailable   = "Unavailable"
	ReasonResolved      = "Resolved"
	ReasonNoSession     = "NoSession"

	ConditionMembersResolved = "MembersResolved"
)

// Static keeps the any-messages channels that MessageChannel objects declare.
type Static struct {
	Client Client
	// AgentNamespace qualifies the short agent names of the members.
	AgentNamespace string
	// Sessions lists the alive sessions of an agent (namespace/name) in a project, the most recently active first.
	Sessions func(ctx context.Context, agent, project string) ([]string, error)
}

// AliveSessions lists the alive sessions of an agent in a project from the sessions table.
func AliveSessions(pool *pgxpool.Pool) func(context.Context, string, string) ([]string, error) {
	return func(ctx context.Context, agent, project string) ([]string, error) {
		rows, err := store.Many[struct {
			ID string `db:"id"`
		}](ctx, pool, `SELECT id FROM sessions WHERE agent = $1 AND project_id = $2 AND state NOT IN ('failed', 'crashed', 'deleted')
			ORDER BY last_activity_at DESC, id`, agent, project)
		out := make([]string, len(rows))
		for i, r := range rows {
			out[i] = r.ID
		}
		return out, err
	}
}

func condition(typ string, ok bool, reason, message string) metav1.Condition {
	status := metav1.ConditionFalse
	if ok {
		status = metav1.ConditionTrue
	}
	return metav1.Condition{Type: typ, Status: status, Reason: reason, Message: message}
}

// Sync makes the channel of ch match its spec and returns the status that results: the channel is
// created (or found, or reopened), its topic set, and the alive sessions of its member agents are
// invited and the ones that are no longer wanted removed, as status.members records. It returns
// an error when any-messages cannot be reached; the status of that case holds Ready False Unavailable.
func (s *Static) Sync(ctx context.Context, ch v1alpha1.MessageChannel) (v1alpha1.MessageChannelStatus, error) {
	st := ch.Status
	st.Conditions = nil
	tenant, name := string(ch.Spec.Project), ch.Name
	notReady := func(reason, text string) v1alpha1.MessageChannelStatus {
		st.Conditions = []metav1.Condition{condition(v1alpha1.ConditionReady, false, reason, text)}
		return st
	}
	fresh := !ch.Status.Created
	switch out, text := s.Client.Create(ctx, tenant, name, ch.Spec.Topic, ch.Spec.MembersOnly); out {
	case Done:
	case Taken:
		return notReady(ReasonNameHeld, "the channel "+name+" is held by another creator"), nil
	case Retry:
		return notReady(ReasonUnavailable, text), errors.New(text)
	default:
		return notReady(ReasonTenantRefused, text), nil
	}
	if fresh {
		if out, text := s.Client.Unarchive(ctx, tenant, name); out != Done {
			return notReady(ReasonUnavailable, text), errors.New(text)
		}
	}
	if fresh || ch.Generation != ch.Status.ObservedGeneration {
		if out, text := s.Client.SetTopic(ctx, tenant, name, ch.Spec.Topic); out != Done {
			return notReady(ReasonUnavailable, text), errors.New(text)
		}
	}
	st.Created = true
	missing, err := s.members(ctx, ch, &st)
	st.Conditions = []metav1.Condition{condition(v1alpha1.ConditionReady, true, ReasonReady, "the channel "+name+" exists")}
	if len(missing) > 0 {
		st.Conditions = append(st.Conditions, condition(ConditionMembersResolved, false, ReasonNoSession, "no alive session of "+strings.Join(missing, ", ")))
	} else {
		st.Conditions = append(st.Conditions, condition(ConditionMembersResolved, true, ReasonResolved, "every member agent has a session in the channel"))
	}
	return st, err
}

// members resolves the wanted sessions and moves st.Members to them. It returns the agents that have none.
func (s *Static) members(ctx context.Context, ch v1alpha1.MessageChannel, st *v1alpha1.MessageChannelStatus) (missing []string, err error) {
	tenant, name := string(ch.Spec.Project), ch.Name
	var wanted []v1alpha1.MemberStatus
	for _, m := range ch.Spec.Members {
		ids, err := s.Sessions(ctx, s.AgentNamespace+"/"+m.Agent, string(ch.Spec.Project))
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			missing = append(missing, m.Agent)
			continue
		}
		if m.Sessions != v1alpha1.SessionsAll {
			ids = ids[:1]
		}
		trigger := m.Trigger
		if trigger == "" {
			trigger = "all"
		}
		for _, id := range ids {
			wanted = append(wanted, v1alpha1.MemberStatus{Agent: m.Agent, Session: id, Trigger: trigger})
		}
	}
	var kept []v1alpha1.MemberStatus
	var failure error
	for _, cur := range ch.Status.Members {
		if slices.Contains(wanted, cur) {
			kept = append(kept, cur)
			continue
		}
		if out, text := s.Client.Remove(ctx, tenant, name, cur.Session); out != Done {
			kept = append(kept, cur)
			failure = errors.Join(failure, fmt.Errorf("remove %s: %s", cur.Session, text))
		}
	}
	for _, w := range wanted {
		if slices.Contains(kept, w) {
			continue
		}
		switch out, text := s.Client.Invite(ctx, tenant, name, w.Session, string(w.Trigger)); out {
		case Done:
			kept = append(kept, w)
		case Gone, Refused:
			missing = append(missing, w.Agent)
		default:
			failure = errors.Join(failure, fmt.Errorf("invite %s: %s", w.Session, text))
		}
	}
	st.Members = kept
	return missing, failure
}

// Archive archives the channel of ch; a channel that is archived or gone is done.
func (s *Static) Archive(ctx context.Context, ch v1alpha1.MessageChannel) error {
	switch out, text := s.Client.Archive(ctx, string(ch.Spec.Project), ch.Name); {
	case out == Done, out == Failed && strings.HasPrefix(text, "404"):
		return nil
	default:
		return errors.New(text)
	}
}
