package contract

type WakeDisposition string

const (
	WakeSent    WakeDisposition = "sent"
	WakeJoined  WakeDisposition = "joined"
	WakeSpawned WakeDisposition = "spawned"
)

// SpecWakeIn is the wake of an agent about a spec, sent by the spec service for the group of one subscription.
type SpecWakeIn struct {
	Tenant         string `json:"tenant"`
	Agent          string `json:"agent"`
	Session        string `json:"session,omitempty"`
	Group          string `json:"group"`
	Text           string `json:"text"`
	IdempotencyKey string `json:"idempotency_key"`
}

// SpecWakeOut says how the wake was resolved: sent into a session, joined into the group's unfinished run, or a new
// session spawned.
type SpecWakeOut struct {
	Disposition WakeDisposition `json:"disposition"`
	RunID       string          `json:"run_id,omitempty"`
	SessionID   string          `json:"session_id,omitempty"`
}
