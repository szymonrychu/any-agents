package queue_test

import (
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/internal/queue"
)

func TestPoolPlacesNeverShowMoreUsedThanThePoolHas(t *testing.T) {
	for _, c := range []struct {
		total, substrate, held int
		used                   int
		note                   string
	}{
		{16, 0, 2, 2, ""},
		{16, 3, 2, 3, ""},
		{0, 0, 2, 0, "not known"},
		{1, 0, 3, 1, "shrunk"},
	} {
		used, note := queue.PoolPlaces(c.total, c.substrate, c.held)
		if used != c.used || (c.note == "") != (note == "") || !strings.Contains(note, c.note) {
			t.Errorf("%+v: used=%d note=%q", c, used, note)
		}
	}
}
