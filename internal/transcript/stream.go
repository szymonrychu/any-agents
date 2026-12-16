package transcript

import (
	"sort"

	"github.com/a2aproject/a2a-go/v2/a2a"
)

// Stream turns the events of A2A streams into items, one event at a time. It joins the deltas of
// an artifact into one item whose id does not change, masks the whole text so that a secret
// split across deltas is still masked, and holds back the word at the end of a text that can
// still grow. It is for one reader and is not safe for concurrent use.
type Stream struct {
	o     Options
	tasks map[string]*streamTask
	sent  map[string]Item
	seq   int
}

type streamTask struct {
	id     string
	blocks []*block
	index  map[string]*block
	status a2a.TaskStatus
	hist   map[string]bool
	closed bool
}

// NewStream returns a Stream.
func NewStream(o Options) *Stream {
	return &Stream{o: o, tasks: map[string]*streamTask{}, sent: map[string]Item{}}
}

func (s *Stream) task(id string) *streamTask {
	t := s.tasks[id]
	if t == nil {
		t = &streamTask{id: id, index: map[string]*block{}, hist: map[string]bool{}}
		s.tasks[id] = t
	}
	return t
}

func (t *streamTask) put(b *block) *block {
	key := b.src + ":" + b.id
	if old := t.index[key]; old != nil {
		*old = *b
		return old
	}
	t.index[key] = b
	t.blocks = append(t.blocks, b)
	return b
}

// Add takes one event and returns the items it changed, in order: an item that is new or whose
// text, tool or flags differ from what Add returned before. A task event replaces what the stream
// knew of the task. An event that ends the turn or makes it wait releases the held-back words.
func (s *Stream) Add(ev a2a.Event) []Item {
	switch e := ev.(type) {
	case *a2a.Task:
		t := s.task(string(e.ID))
		*t = streamTask{id: string(e.ID), index: map[string]*block{}, hist: map[string]bool{}}
		s.tasks[t.id] = t
		for i, m := range e.History {
			if m != nil {
				t.hist[m.ID] = true
				t.put(messageBlock(m, i))
			}
		}
		for _, a := range e.Artifacts {
			if a != nil {
				b := artifactBlock(a)
				b.open = !quiet(e.Status.State)
				t.put(b)
			}
		}
		t.status = e.Status
		t.closed = quiet(e.Status.State)
		return s.emit(t, t.blocks, true, false)
	case *a2a.TaskStatusUpdateEvent:
		t := s.task(string(e.TaskID))
		var touched []*block
		if m := e.Status.Message; m != nil && (m.Role == a2a.MessageRoleUser || messageIsContent(e.Status.State)) {
			s.seq++
			touched = append(touched, t.put(messageBlock(m, s.seq)))
			t.hist[m.ID] = true
		}
		t.status = e.Status
		if quiet(e.Status.State) {
			t.closed = true
			for _, b := range t.blocks {
				b.open = false
			}
			touched = t.blocks
		}
		return s.emit(t, touched, quiet(e.Status.State), quiet(e.Status.State))
	case *a2a.TaskArtifactUpdateEvent:
		t := s.task(string(e.TaskID))
		if e.Artifact == nil {
			return nil
		}
		b := artifactBlock(e.Artifact)
		b.open = !t.closed
		if old := t.index["a:"+b.id]; old != nil && e.Append {
			old.parts = joinParts(old.parts, b.parts)
			old.open = b.open
			b = old
		} else {
			b = t.put(b)
		}
		return s.emit(t, []*block{b}, false, false)
	case *a2a.Message:
		t := s.task(string(e.TaskID))
		s.seq++
		t.hist[e.ID] = true
		return s.emit(t, []*block{t.put(messageBlock(e, s.seq))}, false, false)
	}
	return nil
}

// messageIsContent says that a status message of a state is content of the conversation and not
// the description of the state: for a state that statusRec describes, the message is its text.
func messageIsContent(state a2a.TaskState) bool {
	return state == a2a.TaskStateWorking || state == a2a.TaskStateSubmitted
}

// joinParts appends the new parts to the old, joining text onto text.
func joinParts(old, add []*a2a.Part) []*a2a.Part {
	out := append([]*a2a.Part(nil), old...)
	for _, p := range add {
		if n := len(out); n > 0 && out[n-1] != nil && p != nil {
			if a, ok := out[n-1].Content.(a2a.Text); ok {
				if b, ok := p.Content.(a2a.Text); ok && out[n-1].Metadata == nil && p.Metadata == nil {
					joined := *out[n-1]
					joined.Content = a + b
					out[n-1] = &joined
					continue
				}
			}
		}
		out = append(out, p)
	}
	return out
}

// Flush releases the words held back and returns the items that changed. Call it when a stream
// ends without an event that ends the turn.
func (s *Stream) Flush() []Item {
	var out []Item
	ids := make([]string, 0, len(s.tasks))
	for id := range s.tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		t := s.tasks[id]
		out = append(out, s.emit(t, t.blocks, false, true)...)
	}
	return out
}

// emit renders the blocks of a task (and its status when withStatus) and returns what changed.
func (s *Stream) emit(t *streamTask, blocks []*block, withStatus, final bool) []Item {
	var out []Item
	add := func(r rec) {
		it := r.finish(s.o, final)
		if r.holds && !final && it.Text == "" && it.Tool == nil {
			return // nothing safe to show yet
		}
		if old, ok := s.sent[it.ID]; ok && sameItem(old, it) {
			return
		}
		s.sent[it.ID] = it
		out = append(out, it)
	}
	for _, b := range blocks {
		for _, r := range b.recs(t.id) {
			add(r)
		}
	}
	if withStatus {
		if r, ok := statusRec(t.id, t.status, func(id string) bool { return id != "" && t.hist[id] }); ok {
			add(r)
		}
	}
	return out
}

func sameItem(a, b Item) bool {
	if a.Text != b.Text || a.Kind != b.Kind || a.Role != b.Role || a.Truncated != b.Truncated || !a.At.Equal(b.At) {
		return false
	}
	if (a.Tool == nil) != (b.Tool == nil) {
		return false
	}
	return a.Tool == nil || *a.Tool == *b.Tool
}
