package sessions

import (
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/transcript"
)

func TestWhatThePurgeRemovedIsNotStoredAgain(t *testing.T) {
	now := time.Now()
	items := []transcript.Item{{ID: "old", At: now.Add(-48 * time.Hour)}, {ID: "new", At: now.Add(-time.Hour)}, {ID: "undated"}}
	got := recent(items, 24*time.Hour, now)
	if len(got) != 2 || got[0].ID != "new" || got[1].ID != "undated" {
		t.Fatalf("kept %+v", got)
	}
	if len(recent(items, 0, now)) != 3 {
		t.Fatal("no retention keeps all")
	}
}
