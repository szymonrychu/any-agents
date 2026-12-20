package contract

import (
	"time"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// DeliveryOutcome says what became of a delivery.
type DeliveryOutcome string

// The delivery outcomes.
const (
	DeliveryAccepted DeliveryOutcome = "accepted"
	DeliveryIgnored  DeliveryOutcome = "ignored"
	DeliveryRejected DeliveryOutcome = "rejected"
	DeliveryFailed   DeliveryOutcome = "failed"
)

// SignatureView says how a webhook verifies its callers. Only names, never values.
type SignatureView struct {
	Type       string    `json:"type" jsonschema:"hmac-sha256, token or none"`
	SecretRef  SecretRef `json:"secret_ref" jsonschema:"the Secret and key that hold the shared secret"`
	Configured bool      `json:"configured" jsonschema:"the Secret and key exist"`
}

// Variable is a name the prompt template of a webhook can use.
type Variable struct {
	Name        string `json:"name" jsonschema:"variable name"`
	Description string `json:"description" jsonschema:"what it holds"`
	Example     string `json:"example,omitempty" jsonschema:"an example value"`
}

// DeliveryRef points at a delivery.
type DeliveryRef struct {
	ID      string          `json:"id" jsonschema:"delivery id"`
	At      time.Time       `json:"at" jsonschema:"when it was received"`
	Outcome DeliveryOutcome `json:"outcome" jsonschema:"what became of it"`
}

// Webhook is the console's view of a Webhook object.
type Webhook struct {
	Name         string         `json:"name" jsonschema:"object name"`
	URL          string         `json:"url" jsonschema:"the URL a sender posts to"`
	Enabled      bool           `json:"enabled" jsonschema:"deliveries are accepted"`
	Signature    SignatureView  `json:"signature" jsonschema:"how callers are verified"`
	Variables    []Variable     `json:"variables" jsonschema:"names the prompt template can use"`
	LastDelivery *DeliveryRef   `json:"last_delivery,omitempty" jsonschema:"the latest delivery"`
	Spec         map[string]any `json:"spec" jsonschema:"the spec of the object as stored"`
	Conditions   []Condition    `json:"conditions,omitempty" jsonschema:"status conditions"`
	ManagedBy    ManagedBy      `json:"managed_by" jsonschema:"where the object comes from and whether it can be written"`
	Version      string         `json:"version" jsonschema:"opaque; send it back with a write, a stale one is a conflict"`
}

// Delivery is one call to a webhook.
type Delivery struct {
	ID         string          `json:"id" jsonschema:"delivery id"`
	Webhook    string          `json:"webhook" jsonschema:"the webhook it came to"`
	ReceivedAt time.Time       `json:"received_at" jsonschema:"when it was received"`
	Event      string          `json:"event" jsonschema:"the event type the sender named"`
	Outcome    DeliveryOutcome `json:"outcome" jsonschema:"what became of it"`
	Reason     string          `json:"reason,omitempty" jsonschema:"why it was ignored, rejected or failed"`
	GroupKey   string          `json:"group_key,omitempty" jsonschema:"the group key the rule gave it"`
	RunID      string          `json:"run_id,omitempty" jsonschema:"the run it started or joined"`
	Payload    map[string]any  `json:"payload,omitempty" jsonschema:"the body, only on delivery_get"`
	ReplayOf   string          `json:"replay_of,omitempty" jsonschema:"set when this delivery is a replay: the id of the delivery it repeats, which keeps its own outcome and run"`
	ReplayedBy *Actor          `json:"replayed_by,omitempty" jsonschema:"who asked for the replay"`
}

// WebhookNameIn addresses one webhook.
type WebhookNameIn struct {
	Name string `json:"name" jsonschema:"webhook name"`
}

// WebhookListIn lists webhooks.
type WebhookListIn struct {
	ops.Page
	ProjectID string `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// WebhookPutIn creates or replaces a webhook.
type WebhookPutIn struct {
	Name    string         `json:"name" jsonschema:"webhook name"`
	Spec    map[string]any `json:"spec" jsonschema:"the spec of the object"`
	Version string         `json:"version,omitempty" jsonschema:"the version being replaced; absent creates, a stale one is a conflict"`
	Why
}

// WebhookDeleteIn deletes a webhook.
type WebhookDeleteIn struct {
	Name    string `json:"name" jsonschema:"webhook name"`
	Version string `json:"version,omitempty" jsonschema:"the version being deleted; a stale one is a conflict"`
	Why
}

// WebhookTestIn renders a webhook against a sample event.
type WebhookTestIn struct {
	Name    string         `json:"name" jsonschema:"webhook name"`
	Event   string         `json:"event" jsonschema:"the event type to test with"`
	Payload map[string]any `json:"payload" jsonschema:"the sample body"`
}

// WebhookTestOut is what a delivery would do. Nothing is started.
type WebhookTestOut struct {
	Matched  bool       `json:"matched" jsonschema:"a rule of the webhook matches"`
	Rule     string     `json:"rule,omitempty" jsonschema:"the rule that matched"`
	GroupKey string     `json:"group_key,omitempty" jsonschema:"the group key it would get"`
	Agent    *AgentRef  `json:"agent,omitempty" jsonschema:"the agent it would run"`
	Title    string     `json:"title,omitempty" jsonschema:"the run title it would get"`
	Prompt   string     `json:"prompt,omitempty" jsonschema:"the rendered prompt"`
	Problems []string   `json:"problems" jsonschema:"template or rule errors"`
	Used     []Variable `json:"used" jsonschema:"the variables the template used"`
}

// DeliveryListIn filters deliveries.
type DeliveryListIn struct {
	ops.Page
	Webhook   string          `json:"webhook,omitempty" jsonschema:"only deliveries of this webhook"`
	Outcome   DeliveryOutcome `json:"outcome,omitempty" jsonschema:"only deliveries with this outcome"`
	ProjectID string          `json:"project_id,omitempty" jsonschema:"only what belongs to this project; an agent is held to its own project"`
}

// DeliveryIDIn addresses one delivery.
type DeliveryIDIn struct {
	ID string `json:"id" jsonschema:"delivery id"`
}
