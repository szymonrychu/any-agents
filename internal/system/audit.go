package system

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// Auditor writes the audit trail to Postgres. The input is redacted by field name by the
// operation wrapper and masked here for secret values inside the text.
type Auditor struct {
	pool *pgxpool.Pool
	log  *slog.Logger
	mask func(string) string
}

var _ ops.Auditor = (*Auditor)(nil)

// NewAuditor returns the Auditor; mask hides secret values in the input.
func NewAuditor(pool *pgxpool.Pool, log *slog.Logger, mask func(string) string) *Auditor {
	return &Auditor{pool: pool, log: log, mask: mask}
}

const recordTimeout = 5 * time.Second

// Record implements ops.Auditor. A failure is logged without the input and does not fail the call.
func (a *Auditor) Record(ctx context.Context, e ops.AuditEntry) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	actor, _ := json.Marshal(e.Actor)
	detail := map[string]any{"kind": e.Kind, "via": e.Actor.Via}
	if e.Code != "" {
		detail["code"] = e.Code
	}
	if len(e.Input) > 0 {
		var in any
		if json.Unmarshal([]byte(a.mask(string(e.Input))), &in) == nil {
			detail["input"] = in
		}
	}
	at := e.At
	if at.IsZero() {
		at = time.Now()
	}
	if _, err := a.pool.Exec(ctx, "INSERT INTO audit (at, actor, action, target, result, detail) VALUES ($1, $2, $3, $4, $5, $6)",
		at, actor, e.Operation, a.mask(e.Target), string(e.Outcome), detail); err != nil {
		a.log.Error("audit record failed", "operation", e.Operation, "actor", e.Actor.Subject, "outcome", e.Outcome, "err", err)
	}
}
