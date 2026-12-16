package app_test

import (
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
)

func TestARefusedLoginOnTheTaskQuestionIsAnOutageAndChangesNoRun(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Say("hi"); tn.Hang() })
	r := w.start(t, nil)
	id := createRun(t, r, "work")
	r.waitRun(t, id, "running")
	fakekagent.Refuse.Store(2)
	defer fakekagent.Refuse.Store(0)
	r.seenDown(t)
	r.away(t, id, time.Hour)
}

func TestARefusedLoginOnASendIsAnOutageNeverStartInvalid(t *testing.T) {
	w := newWorld(t, 4)
	w.fake.OnTurn(func(tn fakekagent.Turn) { tn.Hang() })
	r := w.start(t, nil)
	r.observed(t)
	fakekagent.Refuse.Store(2)
	defer fakekagent.Refuse.Store(0)
	r.seenDown(t)
	id := createRun(t, r, "work")
	time.Sleep(2 * time.Second)
	run := r.run(id)
	if str(run, "state") == "failed" || run["outcome"] != nil {
		t.Fatalf("a refused login failed the start: %v", run)
	}
}
