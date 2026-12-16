package queue

import (
	"errors"
	"fmt"
	"time"
)

// Policy holds the limits of the queue. Zero values take the defaults of DefaultPolicy, so a
// caller sets only what it changes. None of the numbers is a constant of the code: quotas and
// limits per agent come from the RunPolicy resources.
type Policy struct {
	Hold     HoldPolicy
	Recovery RecoveryPolicy
	// Quotas limits, per agent, how many runs of one group may start in a window.
	Quotas map[string]Quota
	// AgentLimits is the most active runs per agent; an agent that is not listed has no limit.
	AgentLimits map[string]int
	// Lease is how long a dispatcher owns a run it is starting; it must be longer than StartTimeout.
	Lease time.Duration
	// StartTimeout bounds one Start call.
	StartTimeout time.Duration
	// SlotGrace is how long a slot that was handed out counts as used even when Capacity does not
	// show the session yet.
	SlotGrace time.Duration
	// VerifyFor is how long an unclear start is checked again before the run fails.
	VerifyFor time.Duration
	// RefusedRetry is the wait after a start that was refused or left unclear.
	RefusedRetry time.Duration
	// NotAcceptedBackoff is the first wait after the agent platform did not accept a message; it
	// doubles with every refusal in a row up to NotAcceptedMax. A run is never dropped for it.
	NotAcceptedBackoff time.Duration
	NotAcceptedMax     time.Duration
	// StopTimeout bounds one Stop call. A stop that fails is tried again after StopBackoff, which
	// doubles up to StopBackoffMax; the run and its slot stay held meanwhile.
	StopTimeout    time.Duration
	StopBackoff    time.Duration
	StopBackoffMax time.Duration
	// StopGiveUp is how long a stop may keep failing before the run shows stop_not_confirmed and asks
	// for a person. It keeps its slot also then, because the session may still run. This limit,
	// VerifyFor, and SilentAfter and SideFor of the recovery count only the time in which the agent
	// platform could be reached (package reach).
	StopGiveUp time.Duration
	// MaxPromptBytes bounds the prompt of a run that events join; MaxEventsPerRun bounds the events
	// that add to it. Events past either limit are still recorded.
	MaxPromptBytes  int
	MaxEventsPerRun int
}

// Masker hides secrets in a text. It runs on every error text that comes from outside before the
// text is stored.
type Masker func(string) string

// NoMask hides nothing. A caller that has no secrets to hide passes it on purpose.
func NoMask(s string) string { return s }

// validate checks a policy after the defaults were filled in.
func (p Policy) validate() error {
	if p.Lease <= p.StartTimeout {
		return fmt.Errorf("queue policy: lease (%s) must be longer than the start timeout (%s), or a start can outlive its lease", p.Lease, p.StartTimeout)
	}
	for name, d := range map[string]time.Duration{"hold quiet": p.Hold.Quiet, "hold max": p.Hold.Max, "silent after": p.Recovery.SilentAfter,
		"backoff": p.Recovery.Backoff, "lease": p.Lease, "start timeout": p.StartTimeout, "slot grace": p.SlotGrace, "verify for": p.VerifyFor,
		"refused retry": p.RefusedRetry, "not accepted backoff": p.NotAcceptedBackoff, "not accepted max": p.NotAcceptedMax,
		"stop timeout": p.StopTimeout, "stop backoff": p.StopBackoff, "stop backoff max": p.StopBackoffMax, "stop give up": p.StopGiveUp,
		"side for": p.Recovery.SideFor, "side backoff": p.Recovery.SideBackoff, "side backoff max": p.Recovery.SideBackoffMax} {
		if d <= 0 {
			return fmt.Errorf("queue policy: %s must be positive", name)
		}
	}
	if p.Recovery.MaxAttempts < 1 || p.Recovery.SideTries < 1 || p.MaxPromptBytes < 1 || p.MaxEventsPerRun < 1 {
		return errors.New("queue policy: max attempts, max prompt bytes and max events per run must be at least 1")
	}
	return nil
}

// HoldPolicy is the grouping window: a run is held until Quiet passes without a new event, and
// at most Max from its first event.
type HoldPolicy struct {
	Quiet time.Duration
	Max   time.Duration
}

// RecoveryPolicy decides when a run is recovered and when it is given up.
type RecoveryPolicy struct {
	// SilentAfter is how long a run without any event is left alone.
	SilentAfter time.Duration
	// MaxAttempts counts all attempts of a run, the first one included.
	MaxAttempts int
	// Backoff is the wait before the next attempt, times the number of attempts so far.
	Backoff time.Duration
	// SideTries and SideFor bound the revert or cancel that a recovery needs: after that many failed
	// tries, or that long after the recovery was decided, the run fails with the cause and the
	// error. SideBackoff is the first pause between tries; it doubles up to SideBackoffMax.
	SideTries      int
	SideFor        time.Duration
	SideBackoff    time.Duration
	SideBackoffMax time.Duration
}

// Quota limits how many runs of one group an agent may start in Window.
type Quota struct {
	Max    int
	Window time.Duration
}

// DefaultPolicy returns the defaults: hold 60 s quiet and 5 min at most, silent after 20 min,
// 3 attempts.
func DefaultPolicy() Policy {
	return Policy{}.withDefaults()
}

func (p Policy) withDefaults() Policy {
	def := func(v *time.Duration, d time.Duration) {
		if *v == 0 {
			*v = d
		}
	}
	def(&p.Hold.Quiet, 60*time.Second)
	def(&p.Hold.Max, 5*time.Minute)
	def(&p.Recovery.SilentAfter, 20*time.Minute)
	def(&p.Recovery.Backoff, 30*time.Second)
	if p.Recovery.MaxAttempts == 0 {
		p.Recovery.MaxAttempts = 3
	}
	def(&p.Lease, 2*time.Minute)
	def(&p.StartTimeout, 90*time.Second)
	def(&p.SlotGrace, 2*time.Minute)
	def(&p.VerifyFor, 10*time.Minute)
	def(&p.RefusedRetry, 15*time.Second)
	def(&p.NotAcceptedBackoff, 30*time.Second)
	def(&p.NotAcceptedMax, 5*time.Minute)
	def(&p.StopTimeout, 30*time.Second)
	def(&p.StopBackoff, 30*time.Second)
	def(&p.StopBackoffMax, 5*time.Minute)
	def(&p.StopGiveUp, time.Hour)
	if p.Recovery.SideTries == 0 {
		p.Recovery.SideTries = 5
	}
	def(&p.Recovery.SideFor, 15*time.Minute)
	def(&p.Recovery.SideBackoff, 15*time.Second)
	def(&p.Recovery.SideBackoffMax, 5*time.Minute)
	if p.MaxPromptBytes == 0 {
		p.MaxPromptBytes = 64 << 10
	}
	if p.MaxEventsPerRun == 0 {
		p.MaxEventsPerRun = 200
	}
	return p
}
