package transcript_test

import (
	"strings"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"

	kagenta2a "github.com/kagent-dev/kagent/go/api/a2a"

	"github.com/szymonrychu/any-agents/internal/transcript"
)

func chunk(artifactID string, appendTo bool, sec int, p *a2a.Part) *a2a.TaskArtifactUpdateEvent {
	return &a2a.TaskArtifactUpdateEvent{TaskID: "task-1", ContextID: "ctx-1", Append: appendTo, Artifact: artifact(artifactID, sec, p)}
}

func status(state a2a.TaskState, m *a2a.Message) *a2a.TaskStatusUpdateEvent {
	ts := t0.Add(time.Hour)
	return &a2a.TaskStatusUpdateEvent{TaskID: "task-1", ContextID: "ctx-1", Status: a2a.TaskStatus{State: state, Message: m, Timestamp: &ts}}
}

func TestStreamJoinsDeltasIntoOneItemWithAStableID(t *testing.T) {
	s := transcript.NewStream(transcript.Options{})
	var id string
	var texts []string
	for i, d := range []string{"Hello", ", ", "wor", "ld!"} {
		for _, it := range s.Add(chunk("reply", i > 0, 1, text(d))) {
			if id == "" {
				id = it.ID
			}
			if it.ID != id || it.Kind != transcript.KindText || it.Role != transcript.RoleAgent || it.TurnID != "task-1" {
				t.Fatalf("delta %d: %+v", i, it)
			}
			texts = append(texts, it.Text)
		}
	}
	// A word that touches the end of the text is held back until more text follows: it could be
	// the start of a secret. "Hello" and "wor" are not shown on their own.
	if strings.Join(texts, "|") != "Hello, |Hello, world!" {
		t.Fatalf("texts = %q", texts)
	}
	if got := s.Add(status(a2a.TaskStateCompleted, nil)); len(got) != 1 || got[0].Kind != transcript.KindStatus {
		t.Fatalf("after the end: %+v", got)
	}
}

func TestStreamNeverShowsAPieceOfASecretSplitAcrossDeltas(t *testing.T) {
	secret := secrets["github classic"]
	s := transcript.NewStream(transcript.Options{})
	var shown []string
	for i, d := range []string{"token is ", secret[:5], secret[5:17], secret[17:30], secret[30:], " and more"} {
		for _, it := range s.Add(chunk("reply", i > 0, 1, text(d))) {
			shown = append(shown, it.Text)
		}
	}
	for _, it := range s.Flush() {
		shown = append(shown, it.Text)
	}
	for _, txt := range shown {
		if strings.Contains(txt, "ghp") && !strings.Contains(txt, "[REDACTED") {
			t.Fatalf("a piece of the secret was shown: %q (all: %q)", txt, shown)
		}
		if strings.Contains(txt, secret[5:17]) {
			t.Fatalf("a piece of the secret was shown: %q", txt)
		}
	}
	if got := shown[len(shown)-1]; got != "token is [REDACTED:github] and more" {
		t.Fatalf("final text = %q", got)
	}
}

func TestStreamMatchesWhatTheStoredTaskGives(t *testing.T) {
	s := transcript.NewStream(transcript.Options{})
	got := map[string]transcript.Item{}
	var order []string
	take := func(items []transcript.Item) {
		for _, it := range items {
			if _, ok := got[it.ID]; !ok {
				order = append(order, it.ID)
			}
			got[it.ID] = it
		}
	}
	user := msg("u1", a2a.MessageRoleUser, 0, text("run the tests"))
	call := msg("a1", a2a.MessageRoleAgent, 1, kagenta2a.NewToolCallPart("c1", "bash", map[string]any{"command": "go test ./..."}))
	res := msg("a2", a2a.MessageRoleAgent, 2, kagenta2a.NewToolResultPart("c1", "bash", map[string]any{"output": "ok"}))
	take(s.Add(&a2a.Task{ID: "task-1", ContextID: "ctx-1", History: []*a2a.Message{user}, Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}))
	take(s.Add(status(a2a.TaskStateWorking, call)))
	take(s.Add(status(a2a.TaskStateWorking, res)))
	take(s.Add(chunk("reply", false, 3, text("all "))))
	take(s.Add(chunk("reply", true, 3, text("green"))))
	take(s.Add(status(a2a.TaskStateCompleted, nil)))

	stored := task(a2a.TaskStateCompleted, []*a2a.Message{user, call, res}, artifact("reply", 3, text("all green")))
	want := transcript.FromTask(stored, transcript.Options{})
	if len(want) != len(got) {
		t.Fatalf("stream gave %d items, the task %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g, ok := got[w.ID]
		if !ok || g.Text != w.Text || g.Kind != w.Kind || g.Role != w.Role || (w.Tool != nil && (g.Tool == nil || *g.Tool != *w.Tool)) || order[i] != w.ID {
			t.Fatalf("item %d: stream %+v, task %+v", i, g, w)
		}
	}
}

func TestStreamSnapshotReplacesWhatItKnew(t *testing.T) {
	s := transcript.NewStream(transcript.Options{})
	s.Add(chunk("reply", false, 1, text("partial wo")))
	items := s.Add(task(a2a.TaskStateCompleted, nil, artifact("reply", 1, text("partial words"))))
	var found bool
	for _, it := range items {
		if it.Text == "partial words" {
			found = true
		}
	}
	if !found {
		t.Fatalf("snapshot items = %+v", items)
	}
}

func TestStreamDoesNotRepeatAnItemThatDidNotChange(t *testing.T) {
	s := transcript.NewStream(transcript.Options{})
	user := msg("u1", a2a.MessageRoleUser, 0, text("hi"))
	first := s.Add(&a2a.Task{ID: "task-1", ContextID: "ctx-1", History: []*a2a.Message{user}, Status: a2a.TaskStatus{State: a2a.TaskStateWorking}})
	again := s.Add(&a2a.Task{ID: "task-1", ContextID: "ctx-1", History: []*a2a.Message{user}, Status: a2a.TaskStatus{State: a2a.TaskStateWorking}})
	if len(first) != 1 || len(again) != 0 {
		t.Fatalf("first %d again %d", len(first), len(again))
	}
}

func TestStreamHoldsNothingBackForAnEndedTurn(t *testing.T) {
	s := transcript.NewStream(transcript.Options{})
	s.Add(chunk("reply", false, 1, text("the answer is 42")))
	if got := s.Flush(); len(got) != 1 || got[0].Text != "the answer is 42" {
		t.Fatalf("flush = %+v", got)
	}
	if got := s.Flush(); len(got) != 0 {
		t.Fatalf("second flush = %+v", got)
	}
}

func TestStreamStatusEvents(t *testing.T) {
	s := transcript.NewStream(transcript.Options{})
	items := s.Add(status(a2a.TaskStateFailed, msg("f1", a2a.MessageRoleAgent, -1, text("boom"))))
	if len(items) != 1 || items[0].Kind != transcript.KindError || items[0].Text != "boom" {
		t.Fatalf("items = %+v", items)
	}
	if got := s.Add(status(a2a.TaskStateWorking, nil)); len(got) != 0 {
		t.Fatalf("a bare working status gave %+v", got)
	}
	if got := s.Add(&a2a.Message{ID: "m", Role: a2a.MessageRoleAgent, TaskID: "task-1", Parts: a2a.ContentParts{text("a loose message")}}); len(got) != 1 || got[0].Text != "a loose message" {
		t.Fatalf("message = %+v", got)
	}
}
