package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// DefaultMaxBody bounds one request body.
const DefaultMaxBody = 8 << 20

// Options configure the mounts.
type Options struct {
	Auth Authenticator
	// MaxBody bounds a request body in bytes (DefaultMaxBody when zero).
	MaxBody int64
	// Heartbeat is the SSE comment interval (15 s when zero).
	Heartbeat time.Duration
	// Identity tells the streams how long the login behind them lasts; nil
	// means no known end.
	Identity IdentitySource
	// Skew is the clock skew allowed at the end of a login (30 s when zero).
	Skew time.Duration
}

// MountOps serves every registry operation under /api/v1.
func MountOps(m *Mux, reg *ops.Registry, o Options) {
	if o.MaxBody <= 0 {
		o.MaxBody = DefaultMaxBody
	}
	for _, op := range reg.Operations() {
		m.add(Route{Method: op.Method, Path: Prefix + op.Path, Operation: op.Name, Schema: op.Input},
			Authenticated(o.Auth, opHandler(op, o.MaxBody)))
	}
}

func opHandler(op *ops.Operation, maxBody int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		input, err := decode(op, r, maxBody, w)
		if err != nil {
			writeError(w, err)
			return
		}
		raw, err := json.Marshal(input)
		if err != nil {
			writeError(w, ops.Internal())
			return
		}
		out, err := op.Invoke(r.Context(), raw)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	})
}

// decode builds the input object of a request: the JSON body (POST, PUT, PATCH)
// or the query (GET, DELETE), plus the path parameters.
func decode(op *ops.Operation, r *http.Request, maxBody int64, w http.ResponseWriter) (map[string]any, error) {
	input := map[string]any{}
	switch op.Method {
	case http.MethodGet, http.MethodDelete:
		for name, vals := range r.URL.Query() {
			v, err := queryValue(op.Input.Properties[name], name, vals)
			if err != nil {
				return nil, err
			}
			if v != nil {
				input[name] = v
			}
		}
	default:
		if len(r.URL.Query()) > 0 {
			return nil, ops.Invalid("%s takes a JSON body, not query parameters", op.Name)
		}
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				return nil, ops.Invalid("request body is larger than %d bytes", maxBody)
			}
			return nil, ops.Invalid("reading the request body: %v", err)
		}
		if len(bytes.TrimSpace(b)) > 0 {
			if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
				return nil, ops.Invalid("a request body must be sent with Content-Type: application/json")
			}
			// UseNumber keeps the digits of an integer above 2^53 until the operation reads them.
			dec := json.NewDecoder(bytes.NewReader(b))
			dec.UseNumber()
			if err := dec.Decode(&input); err != nil || input == nil || dec.Decode(&struct{}{}) != io.EOF {
				return nil, ops.Invalid("request body must be a JSON object")
			}
		}
	}
	for _, p := range op.PathParams() {
		if _, dup := input[p]; dup {
			return nil, ops.Invalid("%q is a path parameter and cannot be sent again", p)
		}
		v, err := scalar(op.Input.Properties[p], p, r.PathValue(p))
		if err != nil {
			return nil, err
		}
		input[p] = v
	}
	return input, nil
}

// queryValue converts the values of one query parameter by the type of the
// input field; an empty value counts as absent.
func queryValue(s *jsonschema.Schema, name string, vals []string) (any, error) {
	if s == nil {
		return nil, ops.Invalid("unknown query parameter %q", name)
	}
	_, list, _ := ops.QueryKind(s)
	if !list {
		if len(vals) > 1 {
			return nil, ops.Invalid("query parameter %q takes one value", name)
		}
		if vals[0] == "" {
			return nil, nil
		}
		return scalar(s, name, vals[0])
	}
	var out []any
	for _, v := range vals {
		if v == "" {
			continue
		}
		x, err := scalar(s.Items, name, v)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	if out == nil {
		return nil, nil
	}
	return out, nil
}

func scalar(s *jsonschema.Schema, name, v string) (any, error) {
	kind, _, _ := ops.QueryKind(s)
	switch kind {
	case "integer":
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, ops.Invalid("%q must be an integer", name)
		}
		return n, nil
	case "number":
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, ops.Invalid("%q must be a number", name)
		}
		return n, nil
	case "boolean":
		switch strings.ToLower(v) {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		return nil, ops.Invalid("%q must be true or false", name)
	}
	return v, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError answers with the status of the error code and the error body; an
// error that is not an *ops.Error is a generic internal error.
func writeError(w http.ResponseWriter, err error) {
	e, _ := ops.FromError(err)
	if e.Code == ops.CodeUnavailable && w.Header().Get("Retry-After") == "" {
		w.Header().Set("Retry-After", "5")
	}
	writeJSON(w, e.HTTPStatus(), ops.Envelope(e))
}

func notFound(r *http.Request) *ops.Error {
	return ops.NotFound("no such route %s %s", r.Method, r.URL.Path)
}
