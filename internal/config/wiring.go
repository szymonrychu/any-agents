package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
)

// Secret is a value that must not show: it prints, marshals and logs as a placeholder. Reveal is
// the one way to read it.
type Secret string

const redacted = "[redacted]"

// String implements fmt.Stringer.
func (Secret) String() string { return redacted }

// GoString implements fmt.GoStringer.
func (Secret) GoString() string { return redacted }

// LogValue implements slog.LogValuer.
func (Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalText implements encoding.TextMarshaler, so JSON and YAML show the placeholder.
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Plain returns the value.
func (s Secret) Plain() string { return string(s) }

// Database says where Postgres is. Set one of the two: the URL in the environment, or the path of a
// file that holds it (a mounted Secret).
type Database struct {
	URL  Secret `koanf:"url"`
	File string `koanf:"file"`
}

// Kagent is the controller the service drives. CA is the path of a PEM bundle that is trusted in
// addition to the system roots, for an https address.
type Kagent struct {
	URL string `koanf:"url"`
	CA  string `koanf:"ca"`
}

// Owner is the identity the service acts as in kagent.
type Owner struct {
	Issuer  string `koanf:"issuer"`
	Subject string `koanf:"subject"`
}

// Limits are the limits of the queue and the watcher. Agent and Quota are JSON maps by agent
// (namespace/name), because an environment variable cannot hold a map.
type Limits struct {
	HoldQuiet time.Duration `koanf:"quiet"`
	HoldMax   time.Duration `koanf:"max"`
	Silent    time.Duration `koanf:"silent"`
	Backoff   time.Duration `koanf:"backoff"`
	Attempts  int           `koanf:"attempts"`
	// Lease is how long a dispatcher owns a run it is starting, Start how long one start may take; the lease must be longer.
	Lease time.Duration `koanf:"lease"`
	Start time.Duration `koanf:"start"`
	Agent string        `koanf:"agent"`
	Quota string        `koanf:"quota"`
	// Poll is how often the watcher looks at a running session besides what its stream says.
	Poll time.Duration `koanf:"poll"`
}

// Retention is how long rows are kept; zero keeps a table for ever.
type Retention struct {
	Events time.Duration `koanf:"events"`
	Audit  time.Duration `koanf:"audit"`
	Keys   time.Duration `koanf:"keys"`
	Visits time.Duration `koanf:"visits"`
	Quotas time.Duration `koanf:"quotas"`

	Transcripts time.Duration `koanf:"transcripts"`
	Deliveries  time.Duration `koanf:"deliveries"`
	Runs        time.Duration `koanf:"runs"`
}

type Webhook struct {
	Listen    string `koanf:"listen"`
	PublicURL string `koanf:"public_url"`
}

type Matrix struct {
	URL       string   `koanf:"url"`
	TokenFile string   `koanf:"token_file"`
	Agents    []string `koanf:"agents"`
}

type Upstreams struct {
	RAG      string `koanf:"rag"`
	SDD      string `koanf:"sdd"`
	Skills   string `koanf:"skills"`
	Messages string `koanf:"messages"`
}

// SkillsFollower keeps the any-skills pins of the templates current. It is off while RepositoryPrefix
// is empty; it reads any-skills as its own client of the identity provider (client credentials).
type SkillsFollower struct {
	RepositoryPrefix string        `koanf:"repository_prefix"`
	Interval         time.Duration `koanf:"interval"`
	ClientID         string        `koanf:"client_id"`
	ClientSecret     Secret        `koanf:"client_secret"`
	TokenURL         string        `koanf:"token_url"`
}

func (c *Config) validateSkillsFollower() error {
	f := c.SkillsFollower
	if f.RepositoryPrefix == "" {
		return nil
	}
	if f.Interval <= 0 {
		return errors.New("skills_follower.interval must be positive")
	}
	if c.Upstreams.Skills == "" || f.ClientID == "" || f.ClientSecret == "" || f.TokenURL == "" {
		return errors.New("skills_follower.repository_prefix is set: upstreams.skills, skills_follower.client_id, client_secret and token_url are required")
	}
	return nil
}

// ToolsSync pushes the tool catalogue to any-skills every Interval. It is off while upstreams.skills is empty
// and uses the identity of skills_follower.
type ToolsSync struct {
	Interval time.Duration `koanf:"interval"`
}

func (c *Config) validateToolsSync() error {
	if c.ToolsSync.Interval <= 0 {
		return errors.New("tools_sync.interval must be positive")
	}
	return nil
}

// MessageRooms gives a session and the sessions it starts an any-messages room. It is off while ClientID
// is empty; it calls any-messages as its own client of the identity provider (client credentials).
type MessageRooms struct {
	ClientID     string        `koanf:"client_id"`
	ClientSecret Secret        `koanf:"client_secret"`
	TokenURL     string        `koanf:"token_url"`
	Trigger      string        `koanf:"trigger"`
	Interval     time.Duration `koanf:"interval"`
}

// Enabled says whether rooms are kept.
func (m MessageRooms) Enabled() bool { return m.ClientID != "" }

func (c *Config) validateMessageRooms() error {
	m := c.MessageRooms
	if !m.Enabled() {
		return nil
	}
	if m.Trigger != "all" && m.Trigger != "mention" {
		return errors.New("message_rooms.trigger must be all or mention")
	}
	if m.Interval <= 0 {
		return errors.New("message_rooms.interval must be positive")
	}
	if c.Upstreams.Messages == "" || m.ClientSecret == "" || m.TokenURL == "" {
		return errors.New("message_rooms.client_id is set: upstreams.messages, message_rooms.client_secret and token_url are required")
	}
	return nil
}

// keysMin is how long idempotency keys are kept at least.
const keysMin = 24 * time.Hour

func defaultWiring(c *Config) {
	c.Limits.Poll = 5 * time.Second
	c.SkillsFollower.Interval = time.Minute
	c.ToolsSync.Interval = 5 * time.Minute
	c.MessageRooms.Trigger, c.MessageRooms.Interval = "all", 15*time.Second
	c.AgentStartsDepth = 3
	c.InboxDeliverTimeout = 20 * time.Second
	c.Auth.Mode = ModeLoopback
	c.Gate = Gate{Listen: "127.0.0.1:8082", InternalListen: "127.0.0.1:8084"}
	c.Forge = Forge{Listen: "127.0.0.1:8086", Tools: []string{"create_pull_request", "merge_pull_request", "create_merge_request", "merge_merge_request"}, Expire: 24 * time.Hour}
	c.Deliver = Deliver{Listen: "127.0.0.1:8087", RecentWithin: time.Hour, WakeSpawnsPerHour: 3, WakesPerGroupPerHour: 12, WakesPerTenantPerHour: 120}
	c.ProjectsFeed = ProjectsFeed{Listen: "127.0.0.1:8088"}
	c.Namespace, c.AgentNamespace = brand.Name, "kagent"
	c.Retention = Retention{Events: 30 * 24 * time.Hour, Audit: 365 * 24 * time.Hour, Keys: keysMin, Visits: 90 * 24 * time.Hour, Quotas: 7 * 24 * time.Hour,
		Transcripts: 30 * 24 * time.Hour, Deliveries: 30 * 24 * time.Hour, Runs: 30 * 24 * time.Hour}
}

// AgentEntry says which actor template an agent uses and, optionally, which worker pool
// (namespace/name) its sessions count against.
type AgentEntry struct {
	Template string `json:"template"`
	Pool     string `json:"pool,omitempty"`
	Project  string `json:"project,omitempty"`
}

func (c *Config) resolveFiles() error {
	if err := readSecret("database", "url", &c.Database.URL, c.Database.File); err != nil {
		return err
	}
	if err := readSecret("auth session key", "value", &c.Auth.SessionKey, c.Auth.SessionKeyFile); err != nil {
		return err
	}
	if c.PublicURL == "" && !c.OIDC() {
		c.PublicURL = "http://" + c.Listen
	}
	if c.Webhook.PublicURL == "" {
		c.Webhook.PublicURL = c.PublicURL
	}
	if c.Auth.Mode == "" {
		c.Auth.Mode = ModeLoopback
	}
	if c.Agents == "" && c.AgentsFile != "" {
		return c.readAgents()
	}
	return nil
}

func readSecret(what, value string, s *Secret, file string) error {
	if file == "" {
		return nil
	}
	if *s != "" {
		return fmt.Errorf("%s: set the %s or the file, not both", what, value)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("%s file: %w", what, err)
	}
	*s = Secret(strings.TrimSpace(string(b)))
	return nil
}

func (c *Config) readAgents() error {
	b, err := os.ReadFile(c.AgentsFile)
	if err != nil {
		return fmt.Errorf("agents file: %w", err)
	}
	c.Agents = string(b)
	return nil
}

func (c *Config) validateWiring() error {
	if c.Retention.Keys < keysMin {
		return fmt.Errorf("retention.keys %s is shorter than 24h: idempotency keys are kept 24h", c.Retention.Keys)
	}
	for name, d := range map[string]time.Duration{"limits.quiet": c.Limits.HoldQuiet, "limits.max": c.Limits.HoldMax, "limits.silent": c.Limits.Silent,
		"limits.backoff": c.Limits.Backoff, "limits.lease": c.Limits.Lease, "limits.start": c.Limits.Start, "limits.poll": c.Limits.Poll, "retention.events": c.Retention.Events, "retention.audit": c.Retention.Audit,
		"retention.visits": c.Retention.Visits, "retention.quotas": c.Retention.Quotas, "retention.transcripts": c.Retention.Transcripts, "retention.deliveries": c.Retention.Deliveries, "retention.runs": c.Retention.Runs} {
		if d < 0 {
			return fmt.Errorf("%s must not be negative", name)
		}
	}
	if c.Webhook.Listen != "" {
		_, port, err := net.SplitHostPort(c.Webhook.Listen)
		if err != nil {
			return fmt.Errorf("webhook.listen %q: %w", c.Webhook.Listen, err)
		}
		if port != "0" && (c.Webhook.Listen == c.Listen || c.Webhook.Listen == c.Metrics.Listen) {
			return fmt.Errorf("webhook.listen %q is taken: webhooks get a listener of their own", c.Webhook.Listen)
		}
	}
	if c.Matrix.URL != "" && c.Matrix.TokenFile == "" {
		return errors.New("matrix.url is set without matrix.token_file: the connector takes only the token of a ServiceAccount")
	}
	if err := c.validateProjects(); err != nil {
		return err
	}
	if _, err := c.AgentStartMap(); err != nil {
		return err
	}
	if _, err := c.AgentReadMap(); err != nil {
		return err
	}
	if c.AgentStartsDepth < 1 {
		return errors.New("agent_starts_depth must be at least 1")
	}
	if c.InboxDeliverTimeout <= 0 {
		return errors.New("inbox_deliver_timeout must be positive")
	}
	if c.Limits.Attempts < 0 {
		return errors.New("limits.attempts must not be negative")
	}
	if c.Limits.Poll == 0 {
		return errors.New("limits.poll must be positive")
	}
	if err := c.validateSkillsFollower(); err != nil {
		return err
	}
	if err := c.validateToolsSync(); err != nil {
		return err
	}
	if err := c.validateMessageRooms(); err != nil {
		return err
	}
	if err := c.validateGate(); err != nil {
		return err
	}
	if err := c.validateForge(); err != nil {
		return err
	}
	if err := c.validateDeliver(); err != nil {
		return err
	}
	if err := c.validateProjectsFeed(); err != nil {
		return err
	}
	_, err := c.PriceMap()
	return err
}

// Require refuses a configuration that cannot run the service, and names every missing setting.
func (c *Config) Require() error {
	var missing []string
	if c.Database.URL == "" {
		missing = append(missing, "the database (set "+brand.EnvPrefix+"DATABASE_URL or "+brand.EnvPrefix+"DATABASE_FILE)")
	}
	if c.Kagent.URL == "" {
		missing = append(missing, "the kagent address (set "+brand.EnvPrefix+"KAGENT_URL)")
	}
	if c.Owner.Issuer == "" || c.Owner.Subject == "" {
		missing = append(missing, "the owner identity (set "+brand.EnvPrefix+"OWNER_ISSUER and "+brand.EnvPrefix+"OWNER_SUBJECT)")
	}
	if c.Gate.URL != "" && c.Gate.Key == "" {
		missing = append(missing, "the key of the push gate (set "+brand.EnvPrefix+"GATE_KEY)")
	}
	return notConfigured(missing)
}

func notConfigured(missing []string) error {
	if len(missing) > 0 {
		return errors.New("not configured: " + strings.Join(missing, "; "))
	}
	return nil
}

func (c *Config) AgentMap() (map[string]AgentEntry, error) {
	out := map[string]AgentEntry{}
	if strings.TrimSpace(c.Agents) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(c.Agents), &out); err != nil {
		return nil, fmt.Errorf("agents is not a JSON map of agent to {template, pool}: %w", err)
	}
	for agent, e := range out {
		if !strings.Contains(agent, "/") || !strings.Contains(e.Template, "/") {
			return nil, fmt.Errorf("agents: %q and its template %q must both be namespace/name", agent, e.Template)
		}
	}
	return out, nil
}

// AgentStartMap parses the agent_starts setting: agent (namespace/name) to the agents it may start.
func (c *Config) AgentStartMap() (map[string][]string, error) {
	return agentMap("agent_starts", c.AgentStarts)
}

// AgentReadMap parses the agent_reads setting: agent (namespace/name) to the agents whose sessions it may also read.
func (c *Config) AgentReadMap() (map[string][]string, error) {
	return agentMap("agent_reads", c.AgentReads)
}

func agentMap(name, raw string) (map[string][]string, error) {
	out := map[string][]string{}
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("%s is not a JSON map of agent to a list of agents: %w", name, err)
	}
	for agent, list := range out {
		if !strings.Contains(agent, "/") {
			return nil, fmt.Errorf("%s: the key %q must be namespace/name", name, agent)
		}
		for _, target := range list {
			if target != "*" && !strings.Contains(target, "/") {
				return nil, fmt.Errorf("%s: %q must be namespace/name or *", name, target)
			}
		}
	}
	return out, nil
}

// QueuePolicy builds the limits of the queue; what is not set takes the queue's default.
func (c *Config) QueuePolicy() (queue.Policy, error) {
	p := queue.Policy{
		Hold:     queue.HoldPolicy{Quiet: c.Limits.HoldQuiet, Max: c.Limits.HoldMax},
		Recovery: queue.RecoveryPolicy{SilentAfter: c.Limits.Silent, MaxAttempts: c.Limits.Attempts, Backoff: c.Limits.Backoff},
		Lease:    c.Limits.Lease, StartTimeout: c.Limits.Start,
	}
	if c.Limits.Agent != "" {
		if err := json.Unmarshal([]byte(c.Limits.Agent), &p.AgentLimits); err != nil {
			return p, fmt.Errorf("limits.agent is not a JSON map of agent to a number: %w", err)
		}
	}
	if c.Limits.Quota != "" {
		var raw map[string]struct {
			Max    int    `json:"max"`
			Window string `json:"window"`
		}
		if err := json.Unmarshal([]byte(c.Limits.Quota), &raw); err != nil {
			return p, fmt.Errorf("limits.quota is not a JSON map of agent to {max, window}: %w", err)
		}
		p.Quotas = map[string]queue.Quota{}
		for agent, q := range raw {
			w, err := time.ParseDuration(q.Window)
			if err != nil || w <= 0 {
				return p, fmt.Errorf("limits.quota: window %q of %s is not a duration", q.Window, agent)
			}
			p.Quotas[agent] = queue.Quota{Max: q.Max, Window: w}
		}
	}
	return p, nil
}

// StoreRetention is the retention of the store tables.
func (c *Config) StoreRetention() store.Retention {
	return store.Retention{Events: c.Retention.Events, Audit: c.Retention.Audit, IdempotencyKeys: c.Retention.Keys,
		Visits: c.Retention.Visits, Quotas: c.Retention.Quotas, Transcripts: c.Retention.Transcripts, Runs: c.Retention.Runs}
}

// Scrub removes the secrets of the configuration from a text, for an error that is about to be printed.
func (c *Config) Scrub(text string) string {
	for _, s := range []Secret{c.Database.URL, c.Auth.SessionKey, c.Gate.Key} {
		if v := s.Plain(); v != "" {
			text = strings.ReplaceAll(text, v, redacted)
		}
	}
	return text
}
