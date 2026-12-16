package sessions

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// toolOf converts the tool of a transcript item; the texts are masked already by the transcript package.
func toolOf(t *transcript.Tool) *contract.ToolCall {
	if t == nil {
		return nil
	}
	out := &contract.ToolCall{CallID: t.CallID, Name: t.Name, Output: t.Output, IsError: t.IsError}
	if t.Input != "" {
		var args map[string]any
		if json.Unmarshal([]byte(t.Input), &args) != nil || args == nil {
			args = map[string]any{"text": t.Input}
		}
		out.Input = args
	}
	return out
}

// itemRow is an item as stored.
type itemRow struct {
	Seq       int64              `db:"seq"`
	ItemID    string             `db:"item_id"`
	TurnID    string             `db:"turn_id"`
	At        time.Time          `db:"at"`
	Role      string             `db:"role"`
	Kind      string             `db:"kind"`
	Text      *string            `db:"text"`
	Tool      *contract.ToolCall `db:"tool"`
	Parent    string             `db:"parent_item_id"`
	Subagent  string             `db:"subagent_id"`
	Truncated bool               `db:"truncated"`
}

const itemCols = "seq, item_id, turn_id, at, role, kind, text, tool, parent_item_id, subagent_id, truncated"

func (s *Service) toItem(r itemRow) contract.Item {
	it := contract.Item{Seq: r.Seq, ID: r.ItemID, TurnID: r.TurnID, At: r.At, Role: contract.ItemRole(r.Role), Kind: contract.ItemKind(r.Kind),
		Tool: r.Tool, ParentItemID: r.Parent, SubagentID: r.Subagent, Truncated: r.Truncated}
	if r.Text != nil {
		it.Text = *r.Text
	}
	return it
}

// activityOf says what a session is doing from its latest item.
func activityOf(it transcript.Item) *contract.Activity {
	a := &contract.Activity{Kind: "writing", Text: transcript.Now([]transcript.Item{it}), Since: it.At}
	switch it.Kind {
	case transcript.KindToolCall:
		a.Kind = "tool"
		a.Tool = it.Tool.Name
	case transcript.KindThought:
		a.Kind = "thinking"
	}
	return a
}
