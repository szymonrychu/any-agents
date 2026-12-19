package transcript_test

import (
	"strings"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	kagenta2a "github.com/kagent-dev/kagent/go/api/a2a"

	"github.com/szymonrychu/any-agents/internal/transcript"
)

func usageMeta(t *testing.T, u kagenta2a.Usage) map[string]any {
	t.Helper()
	md := map[string]any{}
	if err := kagenta2a.AttachUsage(md, u); err != nil {
		t.Fatal(err)
	}
	return md
}

func TestUsageOfReadsTheTaskUsageOfKagent(t *testing.T) {
	counts := func(in, out, cached int64) kagenta2a.TokenCounts {
		return kagenta2a.TokenCounts{InputTokens: in, OutputTokens: out, CachedInputTokens: cached, TotalTokens: in + out}
	}
	md := usageMeta(t, kagenta2a.Usage{
		TokenCounts: counts(150, 60, 20),
		Models: []kagenta2a.ModelUsage{
			{Model: "gpt-a", TokenCounts: counts(100, 40, 20)},
			{Model: "gpt-b", TokenCounts: counts(30, 10, 0)},
		},
	})
	want := []transcript.Usage{
		{Model: "gpt-a", Input: 100, Output: 40, CachedInput: 20},
		{Model: "gpt-b", Input: 30, Output: 10},
		{Input: 20, Output: 10},
	}
	for name, ev := range map[string]a2a.Event{
		"task":   &a2a.Task{Metadata: md},
		"status": &a2a.TaskStatusUpdateEvent{Metadata: md},
	} {
		got := transcript.UsageOf(ev)
		if len(got) != len(want) {
			t.Fatalf("%s: got %+v, want %+v", name, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: row %d = %+v, want %+v", name, i, got[i], want[i])
			}
		}
	}
	if got := transcript.UsageOf(&a2a.Task{}); got != nil {
		t.Fatalf("no metadata gave %+v", got)
	}
}

func TestUsageOfClampsCountsAndCapsTheModelName(t *testing.T) {
	long := strings.Repeat("m", 500)
	md := usageMeta(t, kagenta2a.Usage{
		TokenCounts: kagenta2a.TokenCounts{InputTokens: -5, OutputTokens: 7},
		Models:      []kagenta2a.ModelUsage{{Model: long, TokenCounts: kagenta2a.TokenCounts{InputTokens: -3, OutputTokens: 7}}},
	})
	got := transcript.UsageOf(&a2a.Task{Metadata: md})
	if len(got) != 1 || got[0].Input != 0 || got[0].Output != 7 || len(got[0].Model) != 200 {
		t.Fatalf("got %+v", got)
	}
}
