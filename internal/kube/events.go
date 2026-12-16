package kube

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

// ActorOf is the actor of the call in ctx as the store writes it; the console itself when none.
func ActorOf(ctx context.Context) store.Actor {
	if a, ok := ops.ActorFrom(ctx); ok {
		return store.Actor{Subject: a.Subject, Name: a.Name, Kind: string(a.Kind), Via: string(a.Via), Client: a.Client}
	}
	return store.System
}

// RecordEvent writes the event of a change that Kubernetes already accepted. Kubernetes and
// Postgres have no common transaction, so a failure is logged and the change stands.
func RecordEvent(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, typ string, subject store.Subject, data any) {
	actor := ActorOf(ctx)
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := store.AppendEvent(ctx, tx, store.NewEvent{Type: typ, Subject: subject, Actor: &actor, Data: data})
		return err
	})
	if err != nil {
		log.Error("store an event", "type", typ, "subject", subject.Kind+"/"+subject.ID, "err", Safe(err.Error()))
	}
}
