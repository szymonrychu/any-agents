// Package schedule computes when a Schedule fires: next fire times, a preview
// of the coming runs, and the decision what to do at a given moment.
//
// Fire times follow the wall clock of the zone, like kagent's own scheduler and
// Kubernetes CronJobs: a wall-clock time that does not exist (the hour a
// spring-forward change skips) has no fire that day, and a wall-clock time that
// happens twice (a fall-back change) fires at each occurrence. Expressions that
// match every hour or every few minutes follow elapsed time and are unaffected.
package schedule

import (
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // zone data must not depend on the image

	"github.com/robfig/cron/v3"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
)

const (
	// OnTime is how late a fire may be and still count as on time. A cron
	// expression has a resolution of one minute, so the loop that calls Due
	// is on time when it is less than a minute behind. A fire that is later
	// than this was missed during downtime.
	OnTime = time.Minute
	// MaxPreview is the most runs Preview lists.
	MaxPreview = 100

	defaultZone = "UTC"
	// maxFires bounds the walk over missed fire times in Due; a downtime
	// longer than this many fires is finished on the next call.
	maxFires = 100000
)

// Cron is a parsed five-field expression in one zone.
type Cron struct {
	schedule cron.Schedule
	location *time.Location
}

// Parse reads a five-field cron expression in an IANA zone. An empty zone is
// UTC. "Local" is refused because it would depend on the host.
func Parse(expr, zone string) (*Cron, error) {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return nil, errors.New("schedule must contain five cron fields")
	}
	if zone == "" {
		zone = defaultZone
	}
	if zone == "Local" {
		return nil, errors.New("time zone must not be Local: it would depend on the host")
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return nil, fmt.Errorf("invalid time zone %q: %w", zone, err)
	}
	parsed, err := cron.ParseStandard("CRON_TZ=" + zone + " " + strings.Join(fields, " "))
	if err != nil {
		return nil, fmt.Errorf("invalid schedule: %w", err)
	}
	return &Cron{schedule: parsed, location: location}, nil
}

// Next is the first fire time strictly after the given time, in the zone of
// the schedule. It is the zero time when the schedule never fires again.
func (c *Cron) Next(after time.Time) time.Time {
	next := c.schedule.Next(after)
	if next.IsZero() {
		return next
	}
	return next.In(c.location)
}

func parseSpec(spec v1alpha1.ScheduleSpec) (*Cron, error) {
	zone := ""
	if spec.TimeZone != nil {
		zone = *spec.TimeZone
	}
	return Parse(spec.Schedule, zone)
}

// Validate reports why the schedule and zone of a spec cannot be used.
func Validate(spec v1alpha1.ScheduleSpec) error {
	_, err := parseSpec(spec)
	return err
}

// Preview lists the next n fire times after the given time, in the zone of the
// schedule. It lists fewer when the schedule stops firing.
func Preview(spec v1alpha1.ScheduleSpec, after time.Time, n int) ([]time.Time, error) {
	if n < 1 || n > MaxPreview {
		return nil, fmt.Errorf("preview count must be between 1 and %d", MaxPreview)
	}
	c, err := parseSpec(spec)
	if err != nil {
		return nil, err
	}
	var out []time.Time
	for t := c.Next(after); !t.IsZero() && len(out) < n; t = c.Next(t) {
		out = append(out, t)
	}
	return out, nil
}

// Decision is what to do about a schedule at one moment.
type Decision struct {
	// Run is true when a run must be queued now.
	Run bool
	// FireTime is the scheduled slot of that run. With the schedule it is the
	// unique key of the run: the same slot is never queued twice.
	FireTime time.Time
	// CatchUp is true when the run is late: it stands for fire times that
	// passed while nothing was watching.
	CatchUp bool
	// Skipped counts the fire times that passed and get no run.
	Skipped int
	// Advance is the slot to store as the last fire time handled, so the same
	// fire times are not judged again. It is zero when nothing passed.
	Advance time.Time
	// Next is the first fire time after now, zero when there is none.
	Next time.Time
	// Reason says in words why no run was made, or why the run is late.
	Reason string
}

// Due decides what the schedule does at now, given the last fire time that was
// handled. A schedule that has no last fire time (the zero time) is not behind:
// callers store the time of creation or of the first look as its start.
//
// Fire times that passed while the service was down give one run, on the
// latest slot, however many passed (one catch-up). With missed set to Skip a
// late slot gets no run and only a slot that is on time runs. A suspended
// schedule never runs, and what passed during the suspension is dropped, so a
// resume does not catch up. Overlap with a run that is still going is not
// decided here: it needs the runs.
func Due(spec v1alpha1.ScheduleSpec, lastFire, now time.Time) (Decision, error) {
	c, err := parseSpec(spec)
	if err != nil {
		return Decision{}, err
	}
	decision := Decision{Next: c.Next(now)}
	if lastFire.IsZero() || now.Before(lastFire) {
		if !lastFire.IsZero() {
			decision.Next = c.Next(lastFire)
		}
		return decision, nil
	}
	var latest time.Time
	passed := 0
	for t := c.Next(lastFire); !t.IsZero() && !t.After(now) && passed < maxFires; t = c.Next(t) {
		latest = t
		passed++
	}
	if passed == 0 {
		return decision, nil
	}
	decision.Advance = latest
	decision.Skipped = passed
	late := now.Sub(latest) >= OnTime
	switch {
	case spec.Suspend != nil && *spec.Suspend:
		decision.Reason = "suspended: fire times that passed were dropped"
	case late && spec.Missed != nil && *spec.Missed == v1alpha1.MissedSkip:
		decision.Reason = "missed fire times were dropped: the schedule skips what passed during downtime"
	default:
		decision.Run = true
		decision.FireTime = latest
		decision.Skipped = passed - 1
		decision.CatchUp = late || passed > 1
		if decision.CatchUp {
			decision.Reason = "catch-up run for fire times that passed during downtime"
		}
	}
	return decision, nil
}
