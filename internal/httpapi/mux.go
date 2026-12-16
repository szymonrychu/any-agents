package httpapi

import (
	"net/http"

	"github.com/google/jsonschema-go/jsonschema"
)

// Prefix is the base path of the API.
const Prefix = "/api/v1"

// Route is one registration on the Mux.
type Route struct {
	// Method is empty for a pattern that matches every method.
	Method string
	Path   string
	// Operation names the registry operation served, empty for a transport-only route.
	Operation string
	// Schema is the input schema the route decodes into, for operation routes.
	Schema *jsonschema.Schema
}

// Mux is a ServeMux that remembers every registration, so a test can list the
// routes that really exist rather than the ones the registry says should.
type Mux struct {
	mux    *http.ServeMux
	routes []Route
}

// NewMux returns a Mux whose /api/ subtree answers unknown paths with a JSON 404.
func NewMux() *Mux {
	m := &Mux{mux: http.NewServeMux()}
	m.Handle("", "/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, notFound(r))
	}))
	return m
}

// Handle registers a transport-only route. method may be empty.
func (m *Mux) Handle(method, path string, h http.Handler) {
	m.add(Route{Method: method, Path: path}, h)
}

func (m *Mux) add(r Route, h http.Handler) {
	pattern := r.Path
	if r.Method != "" {
		pattern = r.Method + " " + r.Path
	}
	m.mux.Handle(pattern, h)
	m.routes = append(m.routes, r)
}

// Routes returns every registration in order.
func (m *Mux) Routes() []Route { return append([]Route(nil), m.routes...) }

// ServeHTTP implements http.Handler.
func (m *Mux) ServeHTTP(w http.ResponseWriter, r *http.Request) { m.mux.ServeHTTP(w, r) }
