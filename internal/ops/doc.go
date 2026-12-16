// Package ops is the operation registry: the only way to add an API operation.
//
// An operation is a name, a method and path, a kind, a minimum role, one input
// type and one output type, and a handler. Add derives one JSON schema per input
// and output; the HTTP and MCP transports both serve it, and both call
// Operation.Invoke, the one wrapper that checks the role, validates the input,
// runs the handler and audits writes. tools/gen writes the OpenAPI document from
// the same registry.
package ops
