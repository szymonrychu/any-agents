package contract

import (
	"time"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// ScheduleRun is a run a schedule started.
type ScheduleRun struct {
	RunID string    `json:"run_id" jsonschema:"the run"`
	At    time.Time `json:"at" jsonschema:"when it was started"`
	State RunState  `json:"state" jsonschema:"its state now"`
}

// Schedule is the console's view of a Schedule object.
type Schedule struct {
	Name       string         `json:"name" jsonschema:"object name"`
	Cron       string         `json:"cron" jsonschema:"cron expression"`
	TimeZone   string         `json:"time_zone" jsonschema:"IANA time zone the cron is read in"`
	Paused     bool           `json:"paused" jsonschema:"no runs are started"`
	NextRuns   []time.Time    `json:"next_runs" jsonschema:"the next three start times"`
	LastRun    *ScheduleRun   `json:"last_run,omitempty" jsonschema:"the latest run it started"`
	Spec       map[string]any `json:"spec" jsonschema:"the spec of the object as stored"`
	Conditions []Condition    `json:"conditions,omitempty" jsonschema:"status conditions"`
	ManagedBy  ManagedBy      `json:"managed_by" jsonschema:"where the object comes from and whether it can be written"`
	Version    string         `json:"version" jsonschema:"opaque; send it back with a write, a stale one is a conflict"`
}

// ScheduleNameIn addresses one schedule.
type ScheduleNameIn struct {
	Name string `json:"name" jsonschema:"schedule name"`
}

// ScheduleListIn lists schedules.
type ScheduleListIn struct {
	ops.Page
	ProjectID string `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// SchedulePutIn creates or replaces a schedule.
type SchedulePutIn struct {
	Name    string         `json:"name" jsonschema:"schedule name"`
	Spec    map[string]any `json:"spec" jsonschema:"the spec of the object"`
	Version string         `json:"version,omitempty" jsonschema:"the version being replaced; absent creates, a stale one is a conflict"`
	Why
}

// ScheduleDeleteIn deletes a schedule.
type ScheduleDeleteIn struct {
	Name    string `json:"name" jsonschema:"schedule name"`
	Version string `json:"version,omitempty" jsonschema:"the version being deleted; a stale one is a conflict"`
	Why
}

// ScheduleRunIn starts a schedule now.
type ScheduleRunIn struct {
	Name string `json:"name" jsonschema:"schedule name"`
	Why
}

// ScheduleSetPausedIn pauses or resumes a schedule.
type ScheduleSetPausedIn struct {
	Name   string `json:"name" jsonschema:"schedule name"`
	Paused bool   `json:"paused" jsonschema:"true pauses, false resumes"`
	Why
}

// SchedulePreviewIn asks when a cron would fire.
type SchedulePreviewIn struct {
	Cron     string `json:"cron" jsonschema:"cron expression"`
	TimeZone string `json:"time_zone" jsonschema:"IANA time zone"`
	Count    int    `json:"count" jsonschema:"how many start times to return"`
}

// SchedulePreview is the start times of a cron.
type SchedulePreview struct {
	NextRuns []time.Time `json:"next_runs" jsonschema:"the next start times"`
}
