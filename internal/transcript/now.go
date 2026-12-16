package transcript

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const nowMax = 100

// Now returns a short line about what the turn is doing, from its latest item: "Running: go test
// ./...", "Thinking", "Writing the reply". The items are masked already, so the line is. It is
// empty when there are no items.
func Now(items []Item) string {
	if len(items) == 0 {
		return ""
	}
	last := items[len(items)-1]
	var line string
	switch last.Kind {
	case KindToolCall:
		line = callLine(last.Tool)
	case KindToolResult:
		line = "Read the result of " + last.Tool.Name
	case KindThought:
		line = "Thinking"
	case KindError:
		line = "Failed: " + last.Text
	case KindStatus:
		line = last.Text
	default:
		line = "Writing the reply"
		if last.Role == RoleUser {
			line = "Starting"
		}
	}
	return oneLine(line, nowMax)
}

// commandKeys name the argument that holds a command to run; argKeys name one worth showing.
var (
	commandKeys = []string{"command", "cmd"}
	argKeys     = []string{"query", "url", "path", "file_path", "filepath", "pattern", "prompt", "name", "id"}
)

func callLine(t *Tool) string {
	if t.Name == "code_execution" {
		return "Running code"
	}
	var args map[string]any
	if json.Unmarshal([]byte(t.Input), &args) == nil {
		for _, k := range commandKeys {
			if v, _ := args[k].(string); v != "" {
				return "Running: " + v
			}
		}
		for _, k := range argKeys {
			if v, _ := args[k].(string); v != "" {
				return "Calling " + t.Name + ": " + v
			}
		}
	}
	return "Calling " + t.Name
}

// oneLine puts s on one line of at most max runes.
func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max-3]) + "..."
}
