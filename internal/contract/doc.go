// Package contract is the API of the service: every operation with its input
// and output types, the Service interfaces that implement them, and Register,
// which adds them all to an ops.Registry. Nothing else defines an operation;
// api/openapi.json, api/operations.json and api/events.json are generated from
// what Register adds.
//
// Conventions that hold for every type here: JSON field names are snake_case,
// times are RFC 3339 UTC strings, durations are Go duration strings ("90s",
// "15m"), enums are open (a client treats an unknown value as unknown), an
// agent in a body or output is an AgentRef and in a query filter the string
// "namespace/name", and a secret value is never a field: a Secret is named by
// name and key.
package contract
