package gatelink

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

const (
	maxTries     = 20
	messagesKept = 30 * 24 * time.Hour
)

type Outbox struct{ Pool *pgxpool.Pool }

func (o Outbox) Tell(ctx context.Context, sessionID, key, text string) error {
	_, err := o.Pool.Exec(ctx, "INSERT INTO gate_messages (key, session_id, text) VALUES ($1, $2, $3) ON CONFLICT (key) DO NOTHING", key, sessionID, text)
	return err
}

type Send func(context.Context, contract.SessionSendIn) (contract.SessionSendOut, error)

func Deliver(ctx context.Context, pool *pgxpool.Pool, send Send, log *slog.Logger) error {
	due, err := store.Many[struct {
		Key       string `db:"key"`
		SessionID string `db:"session_id"`
		Text      string `db:"text"`
		Tries     int    `db:"tries"`
	}](ctx, pool, "SELECT key, session_id, text, tries FROM gate_messages WHERE ended_at IS NULL AND after <= now() ORDER BY created_at, key LIMIT 100")
	if err != nil {
		return err
	}
	as := ops.WithActor(ctx, ops.Actor{Subject: store.System.Subject, Name: "push gate", Kind: ops.ActorSystem, Via: ops.ViaAPI})
	for _, m := range due {
		_, err := send(as, contract.SessionSendIn{ID: m.SessionID, Text: m.Text, IdempotencyKey: m.Key})
		if ctx.Err() != nil || errors.Is(err, store.ErrFenced) {
			return err
		}
		ended, why := true, ""
		if err != nil {
			why = transcript.Mask(err.Error())
			e, ok := errors.AsType[*ops.Error](err)
			ended = ok && !e.Retryable || m.Tries+1 >= maxTries
			log.Warn("a message of the gate did not reach its session", "key", m.Key, "session", m.SessionID, "ended", ended, "err", why)
		}
		if err := store.InTx(ctx, pool, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE gate_messages SET tries = tries + 1, after = now() + least(tries + 1, 10) * interval '30 seconds',
				ended_at = CASE WHEN $2 THEN now() END, error = $3 WHERE key = $1`, m.Key, ended, why)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

func PurgeMessages(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, "DELETE FROM gate_messages WHERE ended_at < $1", time.Now().Add(-messagesKept))
	return err
}
