// Package config loads the service configuration with koanf: defaults, then
// environment variables (prefixed by brand.EnvPrefix), then flags; later wins.
package config

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/structs"
	"github.com/knadh/koanf/v2"

	"github.com/szymonrychu/any-agents/internal/brand"
)

// Config is the whole configuration.
type Config struct {
	Listen string `koanf:"listen"`
	// AgentsListen is the listener the agents reach the API and MCP on; empty switches it off.
	AgentsListen string `koanf:"agents_listen"`
	Log          Log    `koanf:"log"`
	Auth         Auth   `koanf:"auth"`
	// Metrics is where /metrics is served: a listener of its own, never the public one.
	Metrics Metrics `koanf:"metrics"`

	Database Database `koanf:"database"`
	Kagent   Kagent   `koanf:"kagent"`
	Owner    Owner    `koanf:"owner"`
	// Agents is a JSON map of agent (namespace/name) to {template, pool}; AgentsFile names a file that holds it.
	Agents     string `koanf:"agents"`
	AgentsFile string `koanf:"agentsfile"`
	Projects   string `koanf:"projects"`
	// ProjectsReserved lists project ids that a console project may not take besides the declared ones.
	ProjectsReserved []string `koanf:"projects_reserved"`
	Global           string   `koanf:"global"`
	Limits           Limits   `koanf:"limits"`
	// AgentStarts is a JSON map of agent to the agents it may start ("*" for all); empty lets no agent start one.
	AgentStarts      string `koanf:"agent_starts"`
	AgentStartsDepth int    `koanf:"agent_starts_depth"`
	// InboxDeliverTimeout is how long session_send waits for the harness of a running session to ack a message before it queues it (20s).
	InboxDeliverTimeout time.Duration `koanf:"inbox_deliver_timeout"`
	// AgentReads is a JSON map of agent to the agents whose sessions it may also read ("*" for all); empty widens nothing. It widens reading
	// only. A session that serves a Matrix chat holds other people's words and is not set apart: an agent listed for the chat agent reads it.
	AgentReads string `koanf:"agent_reads"`
	// AgentFanout lists the agents (namespace/name) that may call run_fanout: start their own agent in one project from a session bound to global.
	AgentFanout []string  `koanf:"agent_fanout"`
	Retention   Retention `koanf:"retention"`

	PublicURL      string `koanf:"public_url"`
	Kubeconfig     string `koanf:"kubeconfig"`
	Namespace      string `koanf:"namespace"`
	AgentNamespace string `koanf:"agent_namespace"`
	// SecretDiscoveryNamespaces are the served namespaces where Secrets labelled for discovery are listed; empty switches discovery off.
	SecretDiscoveryNamespaces []string       `koanf:"secret_discovery_namespaces"`
	Webhook                   Webhook        `koanf:"webhook"`
	Matrix                    Matrix         `koanf:"matrix"`
	Upstreams                 Upstreams      `koanf:"upstreams"`
	UpstreamViews             Upstreams      `koanf:"upstream_views"`
	StartPaused               bool           `koanf:"start_paused"`
	Gate                      Gate           `koanf:"gate"`
	Forge                     Forge          `koanf:"forge"`
	Deliver                   Deliver        `koanf:"deliver"`
	ProjectsFeed              ProjectsFeed   `koanf:"projects_feed"`
	Usage                     Usage          `koanf:"usage"`
	SkillsFollower            SkillsFollower `koanf:"skills_follower"`
	ToolsSync                 ToolsSync      `koanf:"tools_sync"`
	MessageRooms              MessageRooms   `koanf:"message_rooms"`
}

// Log configures logging.
type Log struct {
	Level  string `koanf:"level"`
	Format string `koanf:"format"`
}

type Auth struct {
	Mode            string   `koanf:"mode"`
	Issuer          string   `koanf:"issuer"`
	ClientID        string   `koanf:"client_id"`
	Audiences       []string `koanf:"audiences"`
	Clients         []string `koanf:"clients"`
	ServiceAccounts []string `koanf:"service_accounts"`
	GroupsClaim     string   `koanf:"groups_claim"`
	ViewerGroups    []string `koanf:"viewer_groups"`
	OperatorGroups  []string `koanf:"operator_groups"`
	AdminGroups     []string `koanf:"admin_groups"`
	AgentAudience   string   `koanf:"agent_audience"`
	TrustedOrigins  []string `koanf:"trusted_origins"`
	SessionKey      Secret   `koanf:"session_key"`
	SessionKeyFile  string   `koanf:"session_key_file"`
}

// FlagKeys maps flag names to config keys.
var FlagKeys = map[string]string{
	"listen":     "listen",
	"log-level":  "log.level",
	"log-format": "log.format",
}

// Default is the configuration with nothing set.
func Default() Config {
	c := Config{Listen: "127.0.0.1:8080", Metrics: Metrics{Listen: "127.0.0.1:9090"}, Log: Log{Level: "info", Format: "text"}}
	defaultWiring(&c)
	return c
}

// Load merges defaults, env (a list of KEY=value) and flags (by flag name, see
// FlagKeys) and validates the result. Environment variables with the prefix that
// are not config keys are ignored.
func Load(env []string, flags map[string]string) (*Config, error) {
	k := koanf.New(".")
	defaults, err := structs.Provider(Default(), "koanf").Read()
	if err != nil {
		return nil, err
	}
	if err := k.Load(confmap.Provider(defaults, "."), nil); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, key := range k.Keys() {
		names[strings.ReplaceAll(key, ".", "_")] = key
	}
	fromEnv := map[string]any{}
	for _, kv := range env {
		name, val, ok := strings.Cut(kv, "=")
		if !ok || !strings.HasPrefix(name, brand.EnvPrefix) {
			continue
		}
		key, known := names[strings.ToLower(strings.TrimPrefix(name, brand.EnvPrefix))]
		if _, isList := k.Get(key).([]string); known && isList {
			fromEnv[key] = list(val)
		} else if known {
			fromEnv[key] = val
		}
	}
	if err := k.Load(confmap.Provider(fromEnv, "."), nil); err != nil {
		return nil, err
	}
	fromFlags := map[string]any{}
	for flag, val := range flags {
		key, ok := FlagKeys[flag]
		if !ok {
			return nil, fmt.Errorf("unknown flag %q", flag)
		}
		fromFlags[key] = val
	}
	if err := k.Load(confmap.Provider(fromFlags, "."), nil); err != nil {
		return nil, err
	}
	var c Config
	if err := k.Unmarshal("", &c); err != nil {
		return nil, err
	}
	if err := c.resolveFiles(); err != nil {
		return nil, err
	}
	return &c, c.validate()
}

func list(s string) []string {
	out := []string{}
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

func (c *Config) validate() error {
	if _, _, err := net.SplitHostPort(c.Listen); err != nil {
		return fmt.Errorf("listen %q: %w", c.Listen, err)
	}
	if c.AgentsListen != "" {
		_, port, err := net.SplitHostPort(c.AgentsListen)
		if err != nil {
			return fmt.Errorf("agents_listen %q: %w", c.AgentsListen, err)
		}
		if port != "0" && (c.AgentsListen == c.Listen || c.AgentsListen == c.Metrics.Listen || c.AgentsListen == c.Webhook.Listen) {
			return fmt.Errorf("agents_listen %q is taken: agents get a listener of their own", c.AgentsListen)
		}
	}
	if c.Metrics.Listen != "" {
		_, port, err := net.SplitHostPort(c.Metrics.Listen)
		if err != nil {
			return fmt.Errorf("metrics.listen %q: %w", c.Metrics.Listen, err)
		}
		if c.Metrics.Listen == c.Listen && port != "0" { // port 0 picks a free port each time
			return fmt.Errorf("metrics.listen %q is the address of the API: metrics get a listener of their own", c.Metrics.Listen)
		}
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("log.level %q is not debug, info, warn or error", c.Log.Level)
	}
	switch c.Log.Format {
	case "text", "json":
	default:
		return fmt.Errorf("log.format %q is not text or json", c.Log.Format)
	}
	if err := c.validateAuth(); err != nil {
		return err
	}
	return c.validateWiring()
}

// Metrics configures the metrics listener; an empty Listen switches it off.
type Metrics struct {
	Listen string `koanf:"listen"`
}
