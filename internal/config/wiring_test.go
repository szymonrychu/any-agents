package config_test

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/config"
)

const dbURL = "postgres://console:hunter2-canary@db.example.com:5432/console"

func TestDatabaseURLComesFromEnvOrFileAndNeverPrints(t *testing.T) {
	c, err := config.Load([]string{brand.EnvPrefix + "DATABASE_URL=" + dbURL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Database.URL.Plain() != dbURL {
		t.Fatalf("url = %q", c.Database.URL.Plain())
	}
	file := filepath.Join(t.TempDir(), "db")
	if err := os.WriteFile(file, []byte(dbURL+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err = config.Load([]string{brand.EnvPrefix + "DATABASE_FILE=" + file}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Database.URL.Plain() != dbURL {
		t.Fatalf("url from file = %q", c.Database.URL.Plain())
	}
	var logged strings.Builder
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("config", "config", c, "url", c.Database.URL)
	for what, text := range map[string]string{
		"%v": fmt.Sprintf("%v", c), "%+v": fmt.Sprintf("%+v", c), "%#v": fmt.Sprintf("%#v", c), "%s": fmt.Sprint(c.Database.URL), "log": logged.String(),
	} {
		if strings.Contains(text, "hunter2-canary") {
			t.Errorf("%s shows the password: %s", what, text)
		}
	}
}

func TestDatabaseURLAndFileTogetherAreRefused(t *testing.T) {
	env := []string{brand.EnvPrefix + "DATABASE_URL=" + dbURL, brand.EnvPrefix + "DATABASE_FILE=/nonexistent"}
	if _, err := config.Load(env, nil); err == nil || !strings.Contains(err.Error(), "database") {
		t.Fatalf("err = %v", err)
	}
}

func TestRequireNamesWhatIsMissing(t *testing.T) {
	c, err := config.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = c.Require()
	if err == nil {
		t.Fatal("an empty configuration was accepted")
	}
	for _, want := range []string{brand.EnvPrefix + "DATABASE_URL", brand.EnvPrefix + "DATABASE_FILE"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not name %s", err, want)
		}
	}
}

func TestLimitsAgentsAndRetention(t *testing.T) {
	env := []string{
		brand.EnvPrefix + "DATABASE_URL=" + dbURL,
		brand.EnvPrefix + "KAGENT_URL=https://kagent.example.com",
		brand.EnvPrefix + "OWNER_ISSUER=https://id.example.com",
		brand.EnvPrefix + "OWNER_SUBJECT=owner",
		brand.EnvPrefix + `AGENTS={"agents/implementor":{"template":"agents/implementor-tpl","pool":"workers/default"}}`,
		brand.EnvPrefix + "LIMITS_SILENT=10m",
		brand.EnvPrefix + "LIMITS_ATTEMPTS=5",
		brand.EnvPrefix + `LIMITS_AGENT={"agents/implementor":2}`,
		brand.EnvPrefix + `LIMITS_QUOTA={"agents/implementor":{"max":3,"window":"12h"}}`,
		brand.EnvPrefix + "RETENTION_EVENTS=48h",
	}
	c, err := config.Load(env, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Require(); err != nil {
		t.Fatal(err)
	}
	agents, err := c.AgentMap()
	if err != nil || agents["agents/implementor"].Template != "agents/implementor-tpl" || agents["agents/implementor"].Pool != "workers/default" {
		t.Fatalf("agents = %+v, %v", agents, err)
	}
	p, err := c.QueuePolicy()
	if err != nil {
		t.Fatal(err)
	}
	if p.Recovery.SilentAfter != 10*time.Minute || p.Recovery.MaxAttempts != 5 || p.AgentLimits["agents/implementor"] != 2 ||
		p.Quotas["agents/implementor"].Max != 3 || p.Quotas["agents/implementor"].Window != 12*time.Hour {
		t.Fatalf("policy = %+v", p)
	}
	if r := c.StoreRetention(); r.Events != 48*time.Hour || r.IdempotencyKeys != 24*time.Hour {
		t.Fatalf("retention = %+v", r)
	}
}

func TestIdempotencyKeysAreKeptAtLeast24Hours(t *testing.T) {
	if _, err := config.Load([]string{brand.EnvPrefix + "RETENTION_KEYS=1h"}, nil); err == nil || !strings.Contains(err.Error(), "24h") {
		t.Fatalf("err = %v", err)
	}
}

func TestMalformedAgentMapIsRefused(t *testing.T) {
	c, err := config.Load([]string{brand.EnvPrefix + "AGENTS={not json"}, nil)
	if err == nil {
		_, err = c.AgentMap()
	}
	if err == nil {
		t.Fatal("malformed agents were accepted")
	}
}

func TestMetricsListenDefaultsToLoopbackAndCannotShareTheAPIListener(t *testing.T) {
	c, err := config.Load(nil, nil)
	if err != nil || c.Metrics.Listen != "127.0.0.1:9090" {
		t.Fatalf("default = %+v, %v", c.Metrics, err)
	}
	c, err = config.Load([]string{brand.EnvPrefix + "METRICS_LISTEN="}, nil)
	if err != nil || c.Metrics.Listen != "" {
		t.Fatalf("an empty value must switch the metrics listener off: %+v, %v", c.Metrics, err)
	}
	if _, err := config.Load([]string{brand.EnvPrefix + "METRICS_LISTEN=127.0.0.1:8080"}, nil); err == nil {
		t.Fatal("the metrics listener on the address of the API was accepted")
	}
	if _, err := config.Load([]string{brand.EnvPrefix + "METRICS_LISTEN=nonsense"}, nil); err == nil {
		t.Fatal("a bad address was accepted")
	}
}

func TestReservedProjectIDsHoldTheDeclaredOnes(t *testing.T) {
	load := func(reserved string) (*config.Config, error) {
		return config.Load([]string{brand.EnvPrefix + "PROJECTS={\"mtg\":{\"title\":\"MTG\"}}", brand.EnvPrefix + "PROJECTS_RESERVED=" + reserved}, nil)
	}
	c, err := load("old-one, other")
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Reserved()
	if err != nil || strings.Join(got, ",") != "default,mtg,old-one,other" {
		t.Fatalf("reserved = %v (%v)", got, err)
	}
	if _, err := load("Bad_Id"); err == nil {
		t.Fatal("an invalid reserved id was accepted")
	}
}

func TestProjectsAndAgentProjects(t *testing.T) {
	load := func(projects, agents string) (*config.Config, error) {
		return config.Load([]string{brand.EnvPrefix + "PROJECTS=" + projects, brand.EnvPrefix + "AGENTS=" + agents}, nil)
	}
	tpl := `"template":"kagent/t"`
	c, err := load(`{"default":{"title":"Default"},"mtg":{"title":"MTG","repositories":{"github":["o/r"],"gitlab":["g/p"]}}}`,
		`{"kagent/a":{`+tpl+`},"kagent/b":{`+tpl+`,"project":"mtg"}}`)
	if err != nil {
		t.Fatal(err)
	}
	projects, _ := c.ProjectMap()
	if projects["mtg"].Title != "MTG" || projects["mtg"].Repositories.GitHub[0] != "o/r" || projects["mtg"].Repositories.GitLab[0] != "g/p" {
		t.Fatalf("projects = %+v", projects)
	}
	agents, _ := c.AgentMap()
	if c.AgentProject(agents["kagent/a"]) != "default" || c.AgentProject(agents["kagent/b"]) != "mtg" {
		t.Fatalf("agents = %+v", agents)
	}
	if c, err = load(``, `{"kagent/a":{`+tpl+`}}`); err != nil {
		t.Fatal(err)
	}
	if projects, _ = c.ProjectMap(); projects["default"].Title == "" {
		t.Fatalf("default project is always declared: %+v", projects)
	}
	for name, in := range map[string][2]string{
		"undeclared project": {`{"default":{"title":"D"}}`, `{"kagent/a":{` + tpl + `,"project":"mtg"}}`},
		"bad id":             {`{"Bad_Id":{"title":"x"}}`, `{}`},
		"global id":          {`{"global":{"title":"x"}}`, `{}`},
		"all id":             {`{"all":{"title":"x"}}`, `{}`},
	} {
		if _, err := load(in[0], in[1]); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestAgentReadsAndStartsRefuseAnAgentOfAnotherProject(t *testing.T) {
	tpl := `"template":"kagent/t"`
	agents := `{"kagent/a":{` + tpl + `},"kagent/b":{` + tpl + `,"project":"mtg"},"kagent/c":{` + tpl + `}}`
	projects := `{"default":{"title":"D"},"mtg":{"title":"M"}}`
	load := func(env, value string) error {
		_, err := config.Load([]string{brand.EnvPrefix + "PROJECTS=" + projects, brand.EnvPrefix + "AGENTS=" + agents, brand.EnvPrefix + env + "=" + value}, nil)
		return err
	}
	for _, env := range []string{"AGENT_READS", "AGENT_STARTS"} {
		if err := load(env, `{"kagent/a":["kagent/c","*"]}`); err != nil {
			t.Errorf("%s inside one project: %v", env, err)
		}
		if err := load(env, `{"kagent/a":["kagent/b"]}`); err == nil {
			t.Errorf("%s naming an agent of another project was accepted", env)
		}
	}
}

func TestGlobalAgents(t *testing.T) {
	tpl := `"template":"kagent/t"`
	agents := `{"kagent/g":{` + tpl + `},"kagent/a":{` + tpl + `},"kagent/p":{` + tpl + `,"project":"mtg"}}`
	projects := `{"default":{"title":"D"},"mtg":{"title":"M"}}`
	load := func(global string) (*config.Config, error) {
		return config.Load([]string{brand.EnvPrefix + "PROJECTS=" + projects, brand.EnvPrefix + "AGENTS=" + agents, brand.EnvPrefix + "GLOBAL=" + global,
			brand.EnvPrefix + `AGENT_STARTS={"kagent/g":["kagent/p","kagent/a"]}`}, nil)
	}
	c, err := load(`{"agents":{"kagent/g":{"grants":{"*":"read","mtg":"write"},"matrix":"mtg"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	global, _ := c.GlobalMap()
	if g := global["kagent/g"]; g.Matrix != "mtg" || g.Grants["mtg"] != "write" || g.Grants["*"] != "read" {
		t.Fatalf("global = %+v", global)
	}
	for name, in := range map[string]string{
		"not an agent":        `{"agents":{"kagent/x":{}}}`,
		"agent with project":  `{"agents":{"kagent/p":{}}}`,
		"grant on undeclared": `{"agents":{"kagent/g":{"grants":{"nope":"read"}}}}`,
		"grant is not a role": `{"agents":{"kagent/g":{"grants":{"mtg":"admin"}}}}`,
		"matrix undeclared":   `{"agents":{"kagent/g":{"matrix":"nope"}}}`,
		"matrix is global":    `{"agents":{"kagent/g":{"matrix":"global"}}}`,
	} {
		if _, err := load(in); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestProjectsFeedNeedsAListenerOfItsOwn(t *testing.T) {
	load := func(listen string) error {
		_, err := config.Load([]string{brand.EnvPrefix + "PROJECTS_FEED_SERVICE_ACCOUNTS=rag/any-rag", brand.EnvPrefix + "PROJECTS_FEED_LISTEN=" + listen,
			brand.EnvPrefix + "DELIVER_SERVICE_ACCOUNTS=rag/any-messages"}, nil)
		return err
	}
	if err := load("127.0.0.1:8088"); err != nil {
		t.Fatal(err)
	}
	if err := load("127.0.0.1:8087"); err == nil {
		t.Fatal("the deliver listener was accepted for the feed")
	}
}
