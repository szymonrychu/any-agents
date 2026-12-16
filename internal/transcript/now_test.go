package transcript_test

import (
	"strings"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"

	kagenta2a "github.com/kagent-dev/kagent/go/api/a2a"

	"github.com/szymonrychu/any-agents/internal/transcript"
)

func nowOf(t *testing.T, state a2a.TaskState, msgs ...*a2a.Message) string {
	t.Helper()
	return transcript.Now(transcript.FromTask(task(state, msgs), transcript.Options{}))
}

func TestNowLine(t *testing.T) {
	user := msg("u1", a2a.MessageRoleUser, 0, text("go"))
	call := func(id, name string, args map[string]any, sec int) *a2a.Message {
		return msg("c"+id, a2a.MessageRoleAgent, sec, kagenta2a.NewToolCallPart(id, name, args))
	}
	result := func(id, name string, sec int) *a2a.Message {
		return msg("r"+id, a2a.MessageRoleAgent, sec, kagenta2a.NewToolResultPart(id, name, "ok"))
	}
	for _, tc := range []struct {
		name  string
		state a2a.TaskState
		msgs  []*a2a.Message
		want  string
	}{
		{"running a command", a2a.TaskStateWorking, []*a2a.Message{user, call("1", "bash", map[string]any{"command": "go test ./..."}, 1)}, "Running: go test ./..."},
		{"another tool with an argument", a2a.TaskStateWorking, []*a2a.Message{user, call("1", "web_search", map[string]any{"query": "kagent a2a"}, 1)}, "Calling web_search: kagent a2a"},
		{"a tool with no argument", a2a.TaskStateWorking, []*a2a.Message{user, call("1", "list_pods", map[string]any{}, 1)}, "Calling list_pods"},
		{"the call finished", a2a.TaskStateWorking, []*a2a.Message{user, call("1", "bash", map[string]any{"command": "ls"}, 1), result("1", "bash", 2)}, "Read the result of bash"},
		{"a second call is the latest", a2a.TaskStateWorking, []*a2a.Message{call("1", "bash", map[string]any{"command": "ls"}, 1), result("1", "bash", 2), call("2", "bash", map[string]any{"command": "make"}, 3)}, "Running: make"},
		{"thinking", a2a.TaskStateWorking, []*a2a.Message{user, msg("t", a2a.MessageRoleAgent, 1, thought("hmm"))}, "Thinking"},
		{"replying", a2a.TaskStateWorking, []*a2a.Message{user, msg("t", a2a.MessageRoleAgent, 1, text("Here is"))}, "Writing the reply"},
		{"only the user spoke", a2a.TaskStateWorking, []*a2a.Message{user}, "Starting"},
		{"waiting for an answer", a2a.TaskStateInputRequired, []*a2a.Message{user}, "Waiting for input"},
		{"failed", a2a.TaskStateFailed, []*a2a.Message{user}, "Failed: The task failed"},
		{"done", a2a.TaskStateCompleted, []*a2a.Message{user, msg("t", a2a.MessageRoleAgent, 1, text("ok"))}, "Completed"},
	} {
		if got := nowOf(t, tc.state, tc.msgs...); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := transcript.Now(nil); got != "" {
		t.Errorf("no items: %q", got)
	}
}

func TestNowLineIsShortOneLineAndMasked(t *testing.T) {
	long := "echo " + strings.Repeat("word ", 100)
	got := nowOf(t, a2a.TaskStateWorking, msg("c", a2a.MessageRoleAgent, 1, kagenta2a.NewToolCallPart("1", "bash", map[string]any{"command": long + "\nsecond line"})))
	if len([]rune(got)) > 100 || strings.Contains(got, "\n") || !strings.HasPrefix(got, "Running: echo word") || !strings.HasSuffix(got, "...") {
		t.Fatalf("now = %q (%d runes)", got, len([]rune(got)))
	}
	leak := nowOf(t, a2a.TaskStateWorking, msg("c", a2a.MessageRoleAgent, 1, kagenta2a.NewToolCallPart("1", "bash", map[string]any{"command": "curl -H '" + "Authorization: Bearer topsecret1' x"})))
	if strings.Contains(leak, "topsecret1") {
		t.Fatalf("now leaks: %q", leak)
	}
}
