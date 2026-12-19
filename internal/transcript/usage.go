package transcript

import (
	"github.com/a2aproject/a2a-go/v2/a2a"
	kagenta2a "github.com/kagent-dev/kagent/go/api/a2a"
)

type Usage struct {
	Model       string
	Input       int64
	Output      int64
	Reasoning   int64
	CachedInput int64
}

func usageOfCounts(model string, c kagenta2a.TokenCounts) Usage {
	return Usage{Model: capModel(model), Input: max(c.InputTokens, 0), Output: max(c.OutputTokens, 0), Reasoning: max(c.ReasoningTokens, 0), CachedInput: max(c.CachedInputTokens, 0)}
}

const maxModelRunes = 200

func capModel(m string) string {
	if r := []rune(m); len(r) > maxModelRunes {
		return string(r[:maxModelRunes])
	}
	return m
}

func UsageOf(ev a2a.Event) []Usage {
	var md map[string]any
	switch e := ev.(type) {
	case *a2a.Task:
		md = e.Metadata
	case *a2a.TaskStatusUpdateEvent:
		md = e.Metadata
	}
	u, ok := kagenta2a.UsageFromMetadata(md)
	if !ok || u.IsZero() {
		return nil
	}
	rest := usageOfCounts("", u.TokenCounts)
	var out []Usage
	for _, m := range u.Models {
		out = append(out, usageOfCounts(m.Model, m.TokenCounts))
		rest.Input -= m.InputTokens
		rest.Output -= m.OutputTokens
		rest.Reasoning -= m.ReasoningTokens
		rest.CachedInput -= m.CachedInputTokens
	}
	if len(out) == 0 || rest.Input > 0 || rest.Output > 0 || rest.Reasoning > 0 || rest.CachedInput > 0 {
		out = append(out, rest)
	}
	return out
}
