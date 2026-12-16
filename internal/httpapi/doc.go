// Package httpapi mounts the operation registry under /api/v1 on a net/http
// ServeMux and serves the two SSE streams. It decodes path parameters, query and
// a JSON body into the operation's input, and every call goes through
// ops.Operation.Invoke, the same wrapper the MCP transport uses.
package httpapi
