package contract

import (
	"context"
)

// AlertKind is a thing that needs a person and may be sent to the owner's Matrix room.
type AlertKind string

// The alert kinds.
const (
	AlertPushHeld        AlertKind = "push_held"
	AlertApproval        AlertKind = "approval"
	AlertQuestion        AlertKind = "question"
	AlertRunFailed       AlertKind = "run_failed"
	AlertStopUnconfirmed AlertKind = "stop_unconfirmed"
	AlertKagentAway      AlertKind = "kagent_away"
)

// AlertSettings says which things are sent to the owner and when. Sending itself is no operation.
type AlertSettings struct {
	Enabled      bool        `json:"enabled" jsonschema:"false sends nothing"`
	Kinds        []AlertKind `json:"kinds" jsonschema:"the kinds that are sent: push_held, approval, question, run_failed, stop_unconfirmed or kagent_away"`
	DelaySeconds int         `json:"delay_seconds" jsonschema:"how long the first item waits so that a burst becomes one message, 0 to 86400"`
	PauseSeconds int         `json:"pause_seconds" jsonschema:"the least time between two messages, 0 to 86400"`
	QuietFrom    string      `json:"quiet_from,omitempty" jsonschema:"start of the quiet hours as HH:MM in time_zone; nothing is composed inside them"`
	QuietTo      string      `json:"quiet_to,omitempty" jsonschema:"end of the quiet hours as HH:MM; before quiet_from means over midnight"`
	TimeZone     string      `json:"time_zone,omitempty" jsonschema:"IANA time zone of the quiet hours, required with them"`
}

// AlertSettingsPutIn replaces the alert settings.
type AlertSettingsPutIn struct {
	AlertSettings
	Why
}

// Alerts serves the alert settings.
type Alerts interface {
	AlertSettingsGet(ctx context.Context, in None) (AlertSettings, error)
	AlertSettingsPut(ctx context.Context, in AlertSettingsPutIn) (AlertSettings, error)
}
