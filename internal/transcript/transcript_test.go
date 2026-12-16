package transcript_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"

	kagenta2a "github.com/kagent-dev/kagent/go/api/a2a"

	"github.com/szymonrychu/any-agents/internal/transcript"
)

var t0 = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func at(sec int) string { return t0.Add(time.Duration(sec) * time.Second).Format(time.RFC3339Nano) }

func msg(id string, role a2a.MessageRole, sec int, parts ...*a2a.Part) *a2a.Message {
	m := &a2a.Message{ID: id, Role: role, Parts: parts}
	if sec >= 0 {
		m.Metadata = map[string]any{kagenta2a.TimelinePositionMetadataKey: at(sec)}
	}
	return m
}

func text(s string) *a2a.Part { return a2a.NewTextPart(s) }

func thought(s string) *a2a.Part {
	p := a2a.NewTextPart(s)
	p.SetMeta(kagenta2a.ThoughtMetadataKey, true)
	return p
}

func task(state a2a.TaskState, history []*a2a.Message, artifacts ...*a2a.Artifact) *a2a.Task {
	ts := t0.Add(time.Hour)
	return &a2a.Task{ID: "task-1", ContextID: "ctx-1", History: history, Artifacts: artifacts, Status: a2a.TaskStatus{State: state, Timestamp: &ts}}
}

func artifact(id string, sec int, parts ...*a2a.Part) *a2a.Artifact {
	a := &a2a.Artifact{ID: a2a.ArtifactID(id), Parts: parts}
	if sec >= 0 {
		a.Metadata = map[string]any{kagenta2a.TimelinePositionMetadataKey: at(sec)}
	}
	return a
}

func kinds(items []transcript.Item) string {
	var out []string
	for _, it := range items {
		out = append(out, string(it.Role)+"/"+string(it.Kind))
	}
	return strings.Join(out, " ")
}

func TestFromTaskBuildsTheConversation(t *testing.T) {
	tk := task(a2a.TaskStateCompleted,
		[]*a2a.Message{msg("u1", a2a.MessageRoleUser, 0, text("hello")), msg("a1", a2a.MessageRoleAgent, 1, thought("thinking it over"))},
		artifact("reply", 2, text("the answer")))
	items := transcript.FromTask(tk, transcript.Options{})
	if kinds(items) != "user/text agent/thought agent/text agent/status" {
		t.Fatalf("items = %s", kinds(items))
	}
	if items[0].Text != "hello" || items[1].Text != "thinking it over" || items[2].Text != "the answer" || items[3].Text != "Completed" {
		t.Fatalf("items = %+v", items)
	}
	for _, it := range items {
		if it.TurnID != "task-1" || it.ID == "" {
			t.Fatalf("item = %+v", it)
		}
	}
	if !items[0].At.Equal(t0) || !items[2].At.Equal(t0.Add(2*time.Second)) || !items[3].At.Equal(t0.Add(time.Hour)) {
		t.Fatalf("at = %v %v %v", items[0].At, items[2].At, items[3].At)
	}
}

func TestIdsAreStableWhenATaskIsReadAgainAndGrows(t *testing.T) {
	h := []*a2a.Message{msg("u1", a2a.MessageRoleUser, 0, text("hello")), msg("a1", a2a.MessageRoleAgent, 1, text("one"))}
	first := transcript.FromTask(task(a2a.TaskStateWorking, h, artifact("reply", 2, text("par"))), transcript.Options{})
	again := transcript.FromTask(task(a2a.TaskStateWorking, h, artifact("reply", 2, text("par"))), transcript.Options{})
	if len(first) != len(again) {
		t.Fatalf("lengths %d %d", len(first), len(again))
	}
	for i := range first {
		if first[i].ID != again[i].ID {
			t.Fatalf("item %d id changed: %s %s", i, first[i].ID, again[i].ID)
		}
	}
	grown := transcript.FromTask(task(a2a.TaskStateCompleted,
		append(h, msg("a2", a2a.MessageRoleAgent, 3, text("two"))), artifact("reply", 2, text("partial answer"))), transcript.Options{})
	ids := map[string]string{}
	for _, it := range grown {
		ids[it.ID] = it.Text
	}
	for _, it := range first {
		if _, ok := ids[it.ID]; !ok {
			t.Fatalf("id %s of %q is gone after the task grew", it.ID, it.Text)
		}
	}
	other := task(a2a.TaskStateWorking, h)
	other.ID = "task-2"
	if transcript.FromTask(other, transcript.Options{})[0].ID == first[0].ID {
		t.Fatal("two tasks gave the same item id")
	}
}

func TestToolCallsAndResultsKeepTheirCallID(t *testing.T) {
	tk := task(a2a.TaskStateCompleted, []*a2a.Message{
		msg("a1", a2a.MessageRoleAgent, 1, kagenta2a.NewToolCallPart("call-1", "bash", map[string]any{"command": "go test ./..."})),
		msg("a2", a2a.MessageRoleAgent, 2, kagenta2a.NewToolResultPart("call-1", "bash", map[string]any{"output": "ok"})),
		msg("a3", a2a.MessageRoleAgent, 3, kagenta2a.NewToolResultPart("call-2", "fetch", map[string]any{"error": "connection refused"})),
		msg("a4", a2a.MessageRoleAgent, 4, kagenta2a.NewToolResultPart("call-3", "mcp", map[string]any{"isError": true, "content": "denied"})),
	})
	items := transcript.FromTask(tk, transcript.Options{})
	if kinds(items) != "agent/tool_call agent/tool_result agent/tool_result agent/tool_result agent/status" {
		t.Fatalf("items = %s", kinds(items))
	}
	call, res, errRes, mcpErr := items[0], items[1], items[2], items[3]
	if call.Tool == nil || call.Tool.CallID != "call-1" || call.Tool.Name != "bash" || call.Tool.Input != `{"command":"go test ./..."}` || call.Tool.IsError {
		t.Fatalf("call = %+v %+v", call, call.Tool)
	}
	if res.Tool.CallID != "call-1" || res.Tool.Output != `{"output":"ok"}` || res.Tool.IsError || res.Tool.Name != "bash" {
		t.Fatalf("result = %+v", res.Tool)
	}
	if !errRes.Tool.IsError || !mcpErr.Tool.IsError {
		t.Fatalf("errors not flagged: %+v %+v", errRes.Tool, mcpErr.Tool)
	}
}

func TestCodeExecutionPartsAreToolItems(t *testing.T) {
	code := a2a.NewDataPart(map[string]any{"code": "print(1)", "language": "PYTHON"})
	code.SetMeta(kagenta2a.PartTypeMetadataKey, "executable_code")
	okRes := a2a.NewDataPart(map[string]any{"outcome": "OUTCOME_OK", "output": "1\n"})
	okRes.SetMeta(kagenta2a.PartTypeMetadataKey, "code_execution_result")
	badRes := a2a.NewDataPart(map[string]any{"outcome": "OUTCOME_FAILED", "output": "boom"})
	badRes.SetMeta(kagenta2a.PartTypeMetadataKey, "code_execution_result")
	items := transcript.FromTask(task(a2a.TaskStateWorking, []*a2a.Message{
		msg("a1", a2a.MessageRoleAgent, 1, code), msg("a2", a2a.MessageRoleAgent, 2, okRes), msg("a3", a2a.MessageRoleAgent, 3, badRes),
	}), transcript.Options{})
	if kinds(items) != "agent/tool_call agent/tool_result agent/tool_result" {
		t.Fatalf("items = %s", kinds(items))
	}
	if items[0].Tool.Name != "code_execution" || !strings.Contains(items[0].Tool.Input, "print(1)") || items[1].Tool.IsError || !items[2].Tool.IsError {
		t.Fatalf("items = %+v %+v %+v", items[0].Tool, items[1].Tool, items[2].Tool)
	}
}

func TestNothingIsDroppedSilently(t *testing.T) {
	raw := a2a.NewRawPart([]byte("0123456789"))
	raw.Filename, raw.MediaType = "dump.bin", "application/octet-stream"
	url := a2a.NewFileURLPart("https://example.com/report.pdf", "application/pdf")
	url.Filename = "report.pdf"
	data := a2a.NewDataPart(map[string]any{"rows": 3})
	items := transcript.FromTask(task(a2a.TaskStateWorking, []*a2a.Message{
		msg("a1", a2a.MessageRoleAgent, 1, raw, url, data, text("")),
	}), transcript.Options{})
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	for i, want := range []string{"dump.bin", "report.pdf", `"rows":3`} {
		if items[i].Kind != transcript.KindText || !strings.Contains(items[i].Text, want) {
			t.Errorf("item %d = %+v, want a description with %q", i, items[i], want)
		}
	}
	if !strings.Contains(items[0].Text, "10 bytes") || !strings.Contains(items[1].Text, "https://example.com/report.pdf") {
		t.Errorf("descriptions = %q %q", items[0].Text, items[1].Text)
	}
}

func TestItemsFollowTheTimelinePosition(t *testing.T) {
	tk := task(a2a.TaskStateCompleted,
		[]*a2a.Message{msg("u1", a2a.MessageRoleUser, 0, text("first")), msg("a2", a2a.MessageRoleAgent, 20, text("late message"))},
		artifact("mid", 10, text("middle artifact")), artifact("nopos", -1, text("after the last position")))
	got := []string{}
	for _, it := range transcript.FromTask(tk, transcript.Options{}) {
		got = append(got, it.Text)
	}
	if strings.Join(got, "|") != "first|middle artifact|late message|after the last position|Completed" {
		t.Fatalf("order = %v", got)
	}
}

func TestStatusItems(t *testing.T) {
	failed := task(a2a.TaskStateFailed, nil)
	failed.Status.Message = msg("f1", a2a.MessageRoleAgent, -1, text("model quota exceeded"))
	items := transcript.FromTask(failed, transcript.Options{})
	if len(items) != 1 || items[0].Kind != transcript.KindError || items[0].Text != "model quota exceeded" {
		t.Fatalf("failed = %+v", items)
	}
	bare := transcript.FromTask(task(a2a.TaskStateFailed, nil), transcript.Options{})
	if len(bare) != 1 || bare[0].Kind != transcript.KindError || bare[0].Text == "" {
		t.Fatalf("bare failure = %+v", bare)
	}
	asking := task(a2a.TaskStateInputRequired, nil)
	asking.Status.Message = msg("q1", a2a.MessageRoleAgent, -1, text("Which environment?"))
	if items = transcript.FromTask(asking, transcript.Options{}); len(items) != 1 || items[0].Kind != transcript.KindStatus || items[0].Text != "Which environment?" {
		t.Fatalf("asking = %+v", items)
	}
	// a status message that is already in the history is not said twice
	dup := task(a2a.TaskStateFailed, []*a2a.Message{msg("f1", a2a.MessageRoleAgent, 1, text("the failure"))})
	dup.Status.Message = msg("f1", a2a.MessageRoleAgent, -1, text("the failure"))
	items = transcript.FromTask(dup, transcript.Options{})
	if n := strings.Count(kinds(items)+" ", "agent/text"); n != 1 {
		t.Fatalf("the status message was repeated: %+v", items)
	}
	if got := transcript.FromTask(task(a2a.TaskStateWorking, nil), transcript.Options{}); len(got) != 0 {
		t.Fatalf("a working task has no status item: %+v", got)
	}
	for state, want := range map[a2a.TaskState]string{a2a.TaskStateCanceled: "Canceled", a2a.TaskStateRejected: "Rejected", a2a.TaskStateAuthRequired: "Authentication required"} {
		if items = transcript.FromTask(task(state, nil), transcript.Options{}); len(items) != 1 || items[0].Text != want || items[0].Kind != transcript.KindStatus {
			t.Errorf("%s = %+v", state, items)
		}
	}
}

func TestConsecutiveTextPartsOfOneSourceAreJoined(t *testing.T) {
	data := a2a.NewDataPart(map[string]any{"x": 1})
	tk := task(a2a.TaskStateWorking, nil, artifact("reply", 1, text("Hel"), text("lo, "), text("world"), data, text("tail")))
	items := transcript.FromTask(tk, transcript.Options{})
	if len(items) != 3 || items[0].Text != "Hello, world" || items[2].Text != "tail" {
		t.Fatalf("items = %+v", items)
	}
}

func TestItemJSON(t *testing.T) {
	it := transcript.Item{ID: "i", TurnID: "t", At: t0, Role: transcript.RoleAgent, Kind: transcript.KindToolCall, Text: "x",
		Tool: &transcript.Tool{CallID: "c", Name: "n", Input: "{}", Output: "o", IsError: true}, Truncated: true}
	b, err := json.Marshal(it)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	tool, _ := m["tool"].(map[string]any)
	for _, k := range []string{"id", "turn_id", "at", "role", "kind", "text", "tool", "truncated"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing key %q in %s", k, b)
		}
	}
	for _, k := range []string{"call_id", "name", "input", "output", "is_error"} {
		if _, ok := tool[k]; !ok {
			t.Errorf("missing tool key %q in %s", k, b)
		}
	}
}
