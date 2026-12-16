// Package brand is the only place that spells the service name, the CRD API
// group and the environment prefix. The name is any-agents, the final name of the
// product (github.com/szymonrychu/any-agents); scripts/rename.sh stays for forks and
// rewrites this file, the module path and every other mention in one pass.
package brand

import "runtime/debug"

const (
	// Name is the service and binary name.
	Name = "any-agents"
	// APIGroup is the group of the Kubernetes CRDs this service owns.
	APIGroup = "console.szymonrychu.github.io"
	// EnvPrefix prefixes every environment variable that configures the service.
	EnvPrefix = "ANY_AGENTS_"
)

// Version is injected with -ldflags "-X <module>/internal/brand.Version=...";
// without it the module version of the build info is used, else "dev".
var Version = ""

func init() {
	if Version != "" {
		return
	}
	Version = "dev"
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		Version = bi.Main.Version
	}
}
