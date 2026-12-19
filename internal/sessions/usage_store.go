package sessions

import (
	"context"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/szymonrychu/any-agents/internal/transcript"
)

func (w *Watcher) recordUsage(ctx context.Context, session, turn string, at time.Time, ev a2a.Event) error {
	for _, u := range transcript.UsageOf(ev) {
		if _, err := w.s.o.Pool.Exec(ctx, `INSERT INTO turn_usage (session_id, turn_id, model, agent, input_tokens, output_tokens, reasoning_tokens, cached_input_tokens, at)
			SELECT id, $2, $3, agent, $4, $5, $6, $7, $8 FROM sessions WHERE id = $1
			ON CONFLICT (session_id, turn_id, model) DO UPDATE SET input_tokens = EXCLUDED.input_tokens, output_tokens = EXCLUDED.output_tokens,
				reasoning_tokens = EXCLUDED.reasoning_tokens, cached_input_tokens = EXCLUDED.cached_input_tokens, at = EXCLUDED.at`,
			session, turn, u.Model, u.Input, u.Output, u.Reasoning, u.CachedInput, at); err != nil {
			return err
		}
	}
	return nil
}
