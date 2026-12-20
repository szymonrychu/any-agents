package ops

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Kind classifies what a call does; it drives audit and the MCP hints.
type Kind string

// The kinds.
const (
	KindRead        Kind = "read"
	KindWrite       Kind = "write"
	KindDestructive Kind = "destructive"
)

// Op is the static description of an operation.
type Op struct {
	// Name is the operationId and the MCP tool name, snake_case.
	Name        string
	Summary     string
	Description string
	Method      string
	// Path is relative to /api/v1 and may hold {parameters}, each an input field.
	Path string
	Kind Kind
	// Role is the lowest role that may call it.
	Role Role
	// AllowAgent lets a kagent agent call it as well.
	AllowAgent   bool
	AgentUngated bool
	// Formerly lists the names this operation had before a rename, snake_case and unique across operations.
	Formerly []string
	// Tag groups the operation in the generated document.
	Tag string
}

var (
	snakeCase = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	pathParam = regexp.MustCompile(`\{([^{}/]+)\}`)
)

// PathParams returns the parameter names of the path in order.
func (o Op) PathParams() []string {
	var out []string
	for _, m := range pathParam.FindAllStringSubmatch(o.Path, -1) {
		out = append(out, m[1])
	}
	return out
}

// routeKey is Method and Path with parameter names erased: the mux treats
// /runs/{id} and /runs/{name} as the same route.
func (o Op) routeKey() string {
	return o.Method + " " + pathParam.ReplaceAllString(o.Path, "{}")
}

func (o Op) validate() error {
	switch {
	case !snakeCase.MatchString(o.Name):
		return fmt.Errorf("name %q is not snake_case", o.Name)
	case strings.TrimSpace(o.Summary) == "":
		return fmt.Errorf("%s: summary is empty", o.Name)
	case o.Method != "GET" && o.Method != "POST" && o.Method != "PUT" && o.Method != "PATCH" && o.Method != "DELETE":
		return fmt.Errorf("%s: method %q is not GET, POST, PUT, PATCH or DELETE", o.Name, o.Method)
	case !strings.HasPrefix(o.Path, "/"):
		return fmt.Errorf("%s: path %q does not start with /", o.Name, o.Path)
	case o.Kind != KindRead && o.Kind != KindWrite && o.Kind != KindDestructive:
		return fmt.Errorf("%s: kind %q is not read, write or destructive", o.Name, o.Kind)
	case slices.ContainsFunc(o.Formerly, func(n string) bool { return !snakeCase.MatchString(n) }):
		return fmt.Errorf("%s: formerly names must be snake_case", o.Name)
	case o.Role.rank() == 0:
		return fmt.Errorf("%s: role %q is not viewer, operator or admin", o.Name, o.Role)
	}
	return nil
}

func (k Kind) audited() bool { return k == KindWrite || k == KindDestructive }
