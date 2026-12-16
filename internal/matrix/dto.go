package matrix

import (
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
)

// The shapes of the connector's API (camelCase), mapped to the contract's.
// Nothing here is kept: a value lives as long as the call that read it.

type agentRefDTO struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

func (a *agentRefDTO) ref() *contract.AgentRef {
	if a == nil {
		return nil
	}
	return &contract.AgentRef{Namespace: a.Namespace, Name: a.Name}
}

type chatDTO struct {
	RoomID         string     `json:"roomID"`
	ObjectName     string     `json:"objectName"`
	Configured     bool       `json:"configured"`
	Kind           string     `json:"kind"`
	Membership     string     `json:"membership"`
	Encrypted      bool       `json:"encrypted"`
	MessageRequest bool       `json:"messageRequest"`
	MemberCount    int        `json:"memberCount"`
	LastEventAt    *time.Time `json:"lastEventAt"`
	Access         struct {
		Allowed bool   `json:"allowed"`
		Reason  string `json:"reason"`
		Rule    string `json:"rule"`
	} `json:"access"`
	AgentRef *agentRefDTO `json:"agentRef"`
	NeedsYou []string     `json:"needsYou"`
	Names    struct {
		Title      string `json:"title"`
		InviteName string `json:"inviteName"`
		Inviter    string `json:"inviter"`
		Waiting    []struct {
			UserID   string    `json:"userID"`
			Name     string    `json:"name"`
			Messages int       `json:"messages"`
			LastAt   time.Time `json:"lastAt"`
		} `json:"waiting"`
	} `json:"names"`
	PageURL string `json:"pageURL"`
	Seen    string `json:"seen"`
}

func (d chatDTO) chat() contract.MatrixChat {
	c := contract.MatrixChat{RoomID: d.RoomID, ObjectName: d.ObjectName, Configured: d.Configured, Kind: d.Kind, Membership: d.Membership,
		Encrypted: d.Encrypted, MessageRequest: d.MessageRequest, MemberCount: d.MemberCount, LastEventAt: d.LastEventAt,
		Access:   contract.MatrixAccess{Allowed: d.Access.Allowed, Reason: d.Access.Reason, Rule: d.Access.Rule},
		AgentRef: d.AgentRef.ref(), NeedsYou: d.NeedsYou, PageURL: d.PageURL, Seen: d.Seen,
		Names: contract.MatrixChatNames{Title: d.Names.Title, InviteName: d.Names.InviteName, Inviter: d.Names.Inviter, Notice: contract.MatrixNotice}}
	for _, w := range d.Names.Waiting {
		c.Names.Waiting = append(c.Names.Waiting, contract.MatrixWaiting{UserID: w.UserID, Name: w.Name, Messages: w.Messages, LastAt: w.LastAt})
	}
	return c
}

type requestDTO struct {
	ID        int          `json:"id"`
	Action    string       `json:"action"`
	State     string       `json:"state"`
	Reason    string       `json:"reason"`
	AgentRef  *agentRefDTO `json:"agentRef"`
	RoomID    string       `json:"roomID"`
	CreatedAt time.Time    `json:"createdAt"`
	DecidedAt *time.Time   `json:"decidedAt"`
	DecidedBy string       `json:"decidedBy"`
	Names     struct {
		Target     string `json:"target"`
		TargetKind string `json:"targetKind"`
		ChatTitle  string `json:"chatTitle"`
		Candidates []struct {
			Pick       string `json:"pick"`
			Name       string `json:"name"`
			UserID     string `json:"userID"`
			FacebookID string `json:"facebookID"`
		} `json:"candidates"`
	} `json:"names"`
	Seen string `json:"seen"`
}

func (d requestDTO) request() contract.MatrixRequest {
	r := contract.MatrixRequest{ID: d.ID, Action: contract.MatrixAction(d.Action), State: contract.MatrixRequestState(d.State), Reason: d.Reason,
		AgentRef: d.AgentRef.ref(), RoomID: d.RoomID, CreatedAt: d.CreatedAt, DecidedAt: d.DecidedAt, DecidedBy: d.DecidedBy, Seen: d.Seen,
		Names: contract.MatrixRequestNames{Target: d.Names.Target, TargetKind: d.Names.TargetKind, ChatTitle: d.Names.ChatTitle, Notice: contract.MatrixNotice}}
	for _, c := range d.Names.Candidates {
		r.Names.Candidates = append(r.Names.Candidates, contract.MatrixCandidate{Pick: c.Pick, Name: c.Name, UserID: c.UserID, FacebookID: c.FacebookID})
	}
	return r
}

type chatResultDTO struct {
	Result string  `json:"result"`
	Item   chatDTO `json:"item"`
}

type requestResultDTO struct {
	Result string     `json:"result"`
	Item   requestDTO `json:"item"`
}

type allowBody struct {
	Seen     string       `json:"seen"`
	AgentRef *agentRefDTO `json:"agentRef,omitempty"`
	Trigger  string       `json:"trigger,omitempty"`
}

type seenBody struct {
	Seen string `json:"seen,omitempty"`
}

type approveBody struct {
	Seen string `json:"seen"`
	Pick string `json:"pick,omitempty"`
}
