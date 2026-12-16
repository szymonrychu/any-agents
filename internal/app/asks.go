package app

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/asks"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/store"
)

type askRows struct{ clock *store.Clock }

func (r askRows) Create(ctx context.Context, tx pgx.Tx, by store.Actor, a asks.Ask) (string, error) {
	made, err := approval.Create(ctx, tx, r.clock, by, approval.Request{Kind: a.Kind, SessionID: a.SessionID, Title: a.Title, Tools: a.Tools, Questions: a.Questions})
	return made.ID, err
}

func (r askRows) Close(ctx context.Context, tx pgx.Tx, by store.Actor, id string, state contract.ApprovalState) error {
	return approval.Close(ctx, tx, r.clock, by, id, state)
}
