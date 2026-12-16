package ops

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"time"
)

// Outcome is how an audited call ended.
type Outcome string

// The outcomes.
const (
	OutcomeOK      Outcome = "ok"
	OutcomeError   Outcome = "error"
	OutcomeRefused Outcome = "refused"
)

// AuditEntry is one audited call.
type AuditEntry struct {
	At        time.Time `json:"at"`
	Actor     Actor     `json:"actor"`
	Operation string    `json:"operation"`
	Kind      Kind      `json:"kind"`
	// Target is the path of the object the call addressed, e.g. /runs/r1.
	Target  string  `json:"target"`
	Outcome Outcome `json:"outcome"`
	// Code is the error code of an error or refusal.
	Code Code `json:"code,omitempty"`
	// Input is the call input as JSON with secret-looking fields removed.
	Input []byte `json:"input,omitempty"`
}

// Auditor receives every write and destructive call, refused ones included.
// Record must not block for long and handles its own failures.
type Auditor interface {
	Record(ctx context.Context, e AuditEntry)
}

var secretKey = regexp.MustCompile(`(?i)(password|passwd|secret|token|credential|api[_-]?key|private[_-]?key|authorization|cookie|bearer)`)

// Redact returns v (decoded JSON) without the fields whose name looks like a
// secret, and without "names" and "seen" (names are chosen by strangers and
// must not be stored), at any depth. The input is not modified.
func Redact(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if k == "names" || k == "seen" || secretKey.MatchString(strings.ToLower(k)) {
				continue
			}
			out[k] = Redact(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = Redact(val)
		}
		return out
	}
	return v
}

// Discard is an Auditor that drops everything. For tests and for the generator,
// which serve nothing; a server must audit for real.
type Discard struct{}

// Record implements Auditor.
func (Discard) Record(context.Context, AuditEntry) {}

type slogAuditor struct{ log *slog.Logger }

// NewSlogAuditor returns an Auditor that writes each entry to log, until the
// audit trail has a store. The input is the redacted one.
func NewSlogAuditor(log *slog.Logger) Auditor { return slogAuditor{log} }

func (a slogAuditor) Record(ctx context.Context, e AuditEntry) {
	a.log.LogAttrs(ctx, slog.LevelInfo, "audit",
		slog.String("actor", e.Actor.Subject), slog.String("actor_kind", string(e.Actor.Kind)),
		slog.String("via", string(e.Actor.Via)), slog.String("client", e.Actor.Client),
		slog.String("operation", e.Operation), slog.String("kind", string(e.Kind)),
		slog.String("target", e.Target), slog.String("outcome", string(e.Outcome)),
		slog.String("code", string(e.Code)), slog.String("input", string(e.Input)))
}
