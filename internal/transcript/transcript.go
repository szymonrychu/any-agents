// Package transcript turns kagent's A2A tasks and stream events into the transcript items the
// console shows: pure functions, no I/O. Small text deltas are joined, nothing is dropped
// silently, known secret formats are masked before anything is cut, and the ids of the items
// are the same every time the same task is read.
package transcript

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a2aproject/a2a-go/v2/a2a"

	kagenta2a "github.com/kagent-dev/kagent/go/api/a2a"
)

// Role says who an item is from.
type Role string

// The roles of an item.
const (
	RoleUser   Role = "user"
	RoleAgent  Role = "agent"
	RoleSystem Role = "system"
)

// Kind says what an item is.
type Kind string

// The kinds of an item.
const (
	KindText       Kind = "text"
	KindThought    Kind = "thought"
	KindToolCall   Kind = "tool_call"
	KindToolResult Kind = "tool_result"
	KindStatus     Kind = "status"
	KindError      Kind = "error"
)

// Tool is the tool part of a tool_call or tool_result item. Input and Output are JSON text, or the
// text itself when the tool said text.
type Tool struct {
	CallID  string `json:"call_id"`
	Name    string `json:"name"`
	Input   string `json:"input"`
	Output  string `json:"output"`
	IsError bool   `json:"is_error"`
}

// Item is one line of a transcript.
type Item struct {
	// ID is stable: the same part of the same task has the same id every time it is read.
	ID string `json:"id"`
	// TurnID is the A2A task id.
	TurnID string    `json:"turn_id"`
	At     time.Time `json:"at"`
	Role   Role      `json:"role"`
	Kind   Kind      `json:"kind"`
	Text   string    `json:"text"`
	Tool   *Tool     `json:"tool"`
	// Truncated says that Text, or the input or output of the tool, was cut.
	Truncated bool `json:"truncated"`
}

// Options sets how much of a long text is kept. Lengths are in runes; 0 takes the default.
type Options struct {
	// MaxText is the longest text of an item (default 20000).
	MaxText int
	// MaxToolIO is the longest input, and the longest output, of a tool (default 8000).
	MaxToolIO int
}

func (o Options) text() int {
	if o.MaxText > 0 {
		return o.MaxText
	}
	return 20000
}

func (o Options) toolIO() int {
	if o.MaxToolIO > 0 {
		return o.MaxToolIO
	}
	return 8000
}

// rec is an item before it is masked and cut.
type rec struct {
	id    string
	turn  string
	at    time.Time
	role  Role
	kind  Kind
	text  string
	tool  *rawTool
	holds bool // the text can still grow: hold back what could be the start of a secret
}

type rawTool struct {
	callID, name string
	input, out   any
	isError      bool
}

// finish masks, then cuts, a record.
func (r rec) finish(o Options, final bool) Item {
	it := Item{ID: r.id, TurnID: r.turn, At: r.at, Role: r.role, Kind: r.kind}
	text := Mask(r.text)
	if r.holds && !final {
		text = text[:len(text)-len(tokenTail(text))]
	}
	it.Text, it.Truncated = cut(text, o.text())
	if r.tool != nil {
		t := &Tool{CallID: r.tool.callID, Name: r.tool.name, IsError: r.tool.isError}
		var c1, c2 bool
		t.Input, c1 = cut(render(r.tool.input), o.toolIO())
		t.Output, c2 = cut(render(r.tool.out), o.toolIO())
		it.Tool = t
		it.Truncated = it.Truncated || c1 || c2
	}
	return it
}

// cut keeps the first max runes of s.
func cut(s string, max int) (string, bool) {
	if len(s) <= max { // at most max runes: a rune is at least a byte
		return s, false
	}
	if utf8.RuneCountInString(s) <= max {
		return s, false
	}
	n := 0
	for i := range s {
		if n == max {
			return s[:i], true
		}
		n++
	}
	return s, false
}

// render writes a tool's input or output: a string as it is, anything else as compact JSON, with
// secrets masked in every string and in the value of every Authorization header.
func render(v any) string {
	switch x := maskTree(v).(type) {
	case nil:
		return ""
	case string:
		return x
	default:
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(x); err != nil {
			return Mask(fmt.Sprint(x))
		}
		return Mask(strings.TrimSuffix(b.String(), "\n"))
	}
}

func maskTree(v any) any {
	switch x := v.(type) {
	case string:
		return Mask(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			if lk := strings.ToLower(k); lk == "authorization" || lk == "proxy-authorization" {
				if _, isStr := e.(string); isStr {
					out[k] = "[REDACTED:authorization]"
					continue
				}
			}
			out[k] = maskTree(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = maskTree(e)
		}
		return out
	}
	return v
}

func itemID(turn, src, id string, group int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%d", turn, src, id, group)))
	return hex.EncodeToString(sum[:12])
}

// block is the content of one message or artifact.
type block struct {
	src   string // "m" for a message, "a" for an artifact
	id    string
	role  Role
	at    time.Time
	parts []*a2a.Part
	open  bool // an artifact that can still grow
}

// recs turns a block into records: consecutive text parts of one kind join into one item, every
// other part is an item of its own, and a part that cannot be shown as text is described.
func (b *block) recs(turn string) []rec {
	var out []rec
	group := 0
	add := func(r rec) {
		r.id, r.turn, r.at, r.role = itemID(turn, b.src, b.id, group), turn, b.at, b.role
		group++
		out = append(out, r)
	}
	var cur *rec
	flush := func() {
		if cur != nil {
			add(*cur)
			cur = nil
		}
	}
	for _, p := range b.parts {
		if p == nil {
			continue
		}
		if r, ok := toolRec(p); ok {
			flush()
			add(r)
			continue
		}
		var txt string
		kind := KindText
		switch c := p.Content.(type) {
		case a2a.Text:
			txt = string(c)
			if kagenta2a.IsThought(p) {
				kind = KindThought
			}
		default: // a part that is not text is an item of its own
			flush()
			cur = &rec{kind: KindText, text: describe(p)}
			flush()
			continue
		}
		if txt == "" {
			continue
		}
		if cur != nil && cur.kind == kind {
			cur.text += txt
			continue
		}
		flush()
		cur = &rec{kind: kind, text: txt, holds: b.open}
	}
	flush()
	return out
}

// toolRec reads the parts that carry a tool call or its result.
func toolRec(p *a2a.Part) (rec, bool) {
	kind, _ := p.Metadata[kagenta2a.PartTypeMetadataKey].(string)
	switch kind {
	case "executable_code", "code_execution_result":
		data, _ := p.Data().(map[string]any)
		if data == nil {
			return rec{}, false
		}
		if kind == "executable_code" {
			return rec{kind: KindToolCall, tool: &rawTool{name: "code_execution", input: data}}, true
		}
		outcome, _ := data["outcome"].(string)
		return rec{kind: KindToolResult, tool: &rawTool{name: "code_execution", out: data["output"], isError: outcome != "" && outcome != "OUTCOME_OK"}}, true
	}
	act, ok := kagenta2a.ParseToolActivity(p)
	if !ok {
		return rec{}, false
	}
	if act.Kind == kagenta2a.ToolCallKind {
		return rec{kind: KindToolCall, tool: &rawTool{callID: act.ID, name: act.Name, input: act.Args}}, true
	}
	return rec{kind: KindToolResult, tool: &rawTool{callID: act.ID, name: act.Name, out: act.Response, isError: responseIsError(act.Response)}}, true
}

// responseIsError reads the usual ways a tool says it failed: an error field, MCP's isError.
func responseIsError(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	for _, k := range []string{"isError", "is_error"} {
		if b, _ := m[k].(bool); b {
			return true
		}
	}
	switch e := m["error"].(type) {
	case nil, bool:
		b, _ := e.(bool)
		return b
	case string:
		return e != ""
	default:
		return true
	}
}

// describe says in text what a part that is not text holds.
func describe(p *a2a.Part) string {
	name := strings.TrimSpace(p.Filename + " " + p.MediaType)
	switch c := p.Content.(type) {
	case a2a.Raw:
		return fmt.Sprintf("[file: %s%d bytes]", prefixed(name), len(c))
	case a2a.URL:
		return fmt.Sprintf("[file: %s%s]", prefixed(name), string(c))
	case a2a.Data:
		return "[data] " + render(c.Value)
	}
	return fmt.Sprintf("[unsupported part: %T]", p.Content)
}

func prefixed(name string) string {
	if name == "" {
		return ""
	}
	return name + ", "
}

func messageBlock(m *a2a.Message, index int) *block {
	id := m.ID
	if id == "" {
		id = fmt.Sprintf("n%d", index)
	}
	role := RoleAgent
	if m.Role == a2a.MessageRoleUser {
		role = RoleUser
	}
	return &block{src: "m", id: id, role: role, at: position(m), parts: m.Parts}
}

func artifactBlock(a *a2a.Artifact) *block {
	return &block{src: "a", id: string(a.ID), role: RoleAgent, at: position(a), parts: a.Parts}
}

func position(c a2a.MetadataCarrier) time.Time {
	t, _ := kagenta2a.TimelinePosition(c)
	return t
}

// statusRec is the record of the state of a task: an error for a failure, a status line for a
// state that ended or waits. A message that the history already holds is not said again.
func statusRec(turn string, st a2a.TaskStatus, inHistory func(string) bool) (rec, bool) {
	var text string
	if m := st.Message; m != nil && !inHistory(m.ID) {
		var parts []string
		for _, p := range m.Parts {
			if t := p.Text(); t != "" {
				parts = append(parts, t)
			}
		}
		text = strings.Join(parts, "\n")
	}
	r := rec{kind: KindStatus, role: RoleAgent, turn: turn}
	if st.Timestamp != nil {
		r.at = *st.Timestamp
	}
	def := ""
	switch st.State {
	case a2a.TaskStateCompleted:
		def = "Completed"
	case a2a.TaskStateFailed:
		r.kind, def = KindError, "The task failed"
	case a2a.TaskStateCanceled:
		def = "Canceled"
	case a2a.TaskStateRejected:
		def = "Rejected"
	case a2a.TaskStateAuthRequired:
		def = "Authentication required"
	case a2a.TaskStateInputRequired:
		def = "Waiting for input"
	default:
		return rec{}, false
	}
	if text == "" {
		text = def
	}
	r.text = text
	r.id = itemID(turn, "s", string(st.State), 0)
	return r, true
}

// FromTask turns a stored task into its items, oldest first: the history, the artifacts, and the
// state of the task. Items are ordered by the timeline position kagent stamps on messages and
// artifacts; one without a position stays after everything that came before it.
func FromTask(task *a2a.Task, o Options) []Item {
	recs := taskRecs(task)
	items := make([]Item, len(recs))
	for i, r := range recs {
		items[i] = r.finish(o, true)
	}
	return items
}

func taskRecs(task *a2a.Task) []rec {
	turn := string(task.ID)
	var blocks []*block
	inHistory := map[string]bool{}
	for i, m := range task.History {
		if m == nil {
			continue
		}
		inHistory[m.ID] = true
		blocks = append(blocks, messageBlock(m, i))
	}
	for _, a := range task.Artifacts {
		if a != nil {
			blocks = append(blocks, artifactBlock(a))
		}
	}
	created, _ := kagenta2a.TaskCreatedAt(task)
	last := created
	for _, b := range blocks { // a block without a position takes the one before it
		if b.at.IsZero() {
			b.at = last
		}
		if b.at.After(last) {
			last = b.at
		}
	}
	sort.SliceStable(blocks, func(i, j int) bool { return blocks[i].at.Before(blocks[j].at) })
	var out []rec
	for _, b := range blocks {
		out = append(out, b.recs(turn)...)
	}
	if r, ok := statusRec(turn, task.Status, func(id string) bool { return id != "" && inHistory[id] }); ok {
		out = append(out, r)
	}
	return out
}

// quiet says that a turn in this state has nothing more to say until somebody answers: it ended or
// it waits.
func quiet(s a2a.TaskState) bool {
	return s.Terminal() || s == a2a.TaskStateInputRequired || s == a2a.TaskStateAuthRequired
}
