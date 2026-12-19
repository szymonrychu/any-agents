package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/cli"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestVersionPrintsNameAndVersion(t *testing.T) {
	var out bytes.Buffer
	cmd := cli.NewRootCmd()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"version"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != brand.Name+" "+brand.Version {
		t.Fatalf("got %q", got)
	}
}

// configure gives serve what it needs: a real database and the addresses of kagent and its owner.
func configure(t *testing.T) {
	t.Helper()
	t.Setenv(brand.EnvPrefix+"DATABASE_URL", storetest.EmptyURL(t))
	t.Setenv(brand.EnvPrefix+"KAGENT_URL", "http://kagent.example.com:8083")
	t.Setenv(brand.EnvPrefix+"OWNER_ISSUER", "https://id.example.com")
	t.Setenv(brand.EnvPrefix+"METRICS_LISTEN", "127.0.0.1:0")
	t.Setenv(brand.EnvPrefix+"OWNER_SUBJECT", "owner")
}

func TestServeRefusesToStartWithoutADatabase(t *testing.T) {
	t.Setenv(brand.EnvPrefix+"DATABASE_URL", "")
	cmd := cli.NewRootCmd(cli.WithOnListen(func(net.Addr) { t.Error("must not listen") }))
	cmd.SetArgs([]string{"serve", "--listen", "127.0.0.1:0"})
	cmd.SetErr(io.Discard)
	err := cmd.Execute()
	var ce *cli.ConfigError
	if !errors.As(err, &ce) || cli.ExitCode(err) != 78 || !strings.Contains(err.Error(), brand.EnvPrefix+"DATABASE_URL") {
		t.Fatalf("err = %v, exit %d", err, cli.ExitCode(err))
	}
}

func TestServeHelpAndErrorsNeverShowTheDatabasePassword(t *testing.T) {
	t.Setenv(brand.EnvPrefix+"DATABASE_URL", "postgres://console:hunter2-canary@127.0.0.1:1/console?connect_timeout=1")
	t.Setenv(brand.EnvPrefix+"KAGENT_URL", "http://kagent.example.com:8083")
	t.Setenv(brand.EnvPrefix+"OWNER_ISSUER", "https://id.example.com")
	t.Setenv(brand.EnvPrefix+"METRICS_LISTEN", "127.0.0.1:0")
	t.Setenv(brand.EnvPrefix+"OWNER_SUBJECT", "owner")
	var help bytes.Buffer
	cmd := cli.NewRootCmd()
	cmd.SetOut(&help)
	cmd.SetArgs([]string{"serve", "--help"})
	if err := cmd.Execute(); err != nil || strings.Contains(help.String(), "hunter2-canary") {
		t.Fatalf("help %v: %s", err, help.String())
	}
	var stderr bytes.Buffer
	cmd = cli.NewRootCmd()
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"serve", "--listen", "127.0.0.1:0"})
	err := cmd.Execute()
	if err == nil || strings.Contains(err.Error()+stderr.String(), "hunter2-canary") {
		t.Fatalf("err = %v, stderr %s", err, stderr.String())
	}
}

func TestServeRefusesANonLoopbackAddressWithoutAuth(t *testing.T) {
	cmd := cli.NewRootCmd(cli.WithOnListen(func(net.Addr) { t.Error("must not listen") }))
	cmd.SetArgs([]string{"serve", "--listen", "0.0.0.0:0"})
	cmd.SetErr(io.Discard)
	err := cmd.Execute()
	var ce *cli.ConfigError
	if !errors.As(err, &ce) || cli.ExitCode(err) != 78 {
		t.Fatalf("err = %v, exit %d", err, cli.ExitCode(err))
	}
}

func TestServeRefusesWrongSignInSettingsAndNeverFallsBackToLoopback(t *testing.T) {
	good := map[string]string{
		"AUTH_MODE": "oidc", "AUTH_ISSUER": "https://id.example.com", "AUTH_CLIENT_ID": "web", "AUTH_AUDIENCES": "api",
		"AUTH_ADMIN_GROUPS": "admins", "AUTH_SESSION_KEY": strings.Repeat("k", 32), "PUBLIC_URL": "https://agents.example.com",
	}
	for name, c := range map[string]struct{ key, value string }{
		"no issuer":                    {"AUTH_ISSUER", ""},
		"plain http issuer":            {"AUTH_ISSUER", "http://id.example.com"},
		"no client":                    {"AUTH_CLIENT_ID", ""},
		"no audience":                  {"AUTH_AUDIENCES", ""},
		"no group":                     {"AUTH_ADMIN_GROUPS", ""},
		"no public address":            {"PUBLIC_URL", ""},
		"no session key":               {"AUTH_SESSION_KEY", ""},
		"short session key":            {"AUTH_SESSION_KEY", "short"},
		"session key twice":            {"AUTH_SESSION_KEY_FILE", "/nowhere"},
		"the audience kagent uses":     {"AUTH_AGENT_AUDIENCE", "kagent-agent-info"},
		"the audience of the git gate": {"AUTH_AGENT_AUDIENCE", brand.Name + "-git"},
		"unknown mode":                 {"AUTH_MODE", "none"},
		"oidc settings without a mode": {"AUTH_MODE", ""},
	} {
		t.Run(name, func(t *testing.T) {
			configure(t)
			for k, v := range good {
				t.Setenv(brand.EnvPrefix+k, v)
			}
			t.Setenv(brand.EnvPrefix+c.key, c.value)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := cli.NewRootCmd(cli.WithOnListen(func(net.Addr) { t.Error("must not listen"); cancel() }))
			cmd.SetArgs([]string{"serve", "--listen", "127.0.0.1:0"})
			cmd.SetErr(io.Discard)
			if err := cmd.ExecuteContext(ctx); cli.ExitCode(err) != 78 {
				t.Fatalf("err = %v, exit %d", err, cli.ExitCode(err))
			}
		})
	}
}

func TestUnknownFlagIsAUsageError(t *testing.T) {
	cmd := cli.NewRootCmd()
	cmd.SetArgs([]string{"serve", "--nope"})
	cmd.SetErr(io.Discard)
	cmd.SetOut(io.Discard)
	if err := cmd.Execute(); cli.ExitCode(err) != 2 {
		t.Fatalf("err = %v, exit %d", err, cli.ExitCode(err))
	}
}

// start runs serve on a free loopback port and returns its base URL.
func start(t *testing.T, args ...string) (string, func() error) {
	t.Helper()
	addr := make(chan net.Addr, 1)
	configure(t)
	cmd := cli.NewRootCmd(cli.WithOnListen(func(a net.Addr) { addr <- a }))
	cmd.SetArgs(append([]string{"serve", "--listen", "127.0.0.1:0"}, args...))
	cmd.SetErr(io.Discard)
	cmd.SetOut(io.Discard)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- cmd.ExecuteContext(ctx) }()
	select {
	case a := <-addr:
		stop := func() error {
			cancel()
			select {
			case err := <-done:
				return err
			case <-time.After(5 * time.Second):
				return errors.New("serve did not stop")
			}
		}
		t.Cleanup(func() { _ = stop() })
		return "http://" + a.String(), stop
	case err := <-done:
		t.Fatalf("serve returned early: %v", err)
	case <-time.After(30 * time.Second): // serve migrates a fresh database before it listens
		t.Fatal("serve did not listen")
	}
	return "", nil
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestServeAnswersHealthAPIAndMCPThenStopsCleanly(t *testing.T) {
	base, stop := start(t)

	if code, _ := get(t, base+"/healthz"); code != 200 {
		t.Fatalf("healthz = %d", code)
	}
	if code, _ := get(t, base+"/readyz"); code != 200 {
		t.Fatalf("readyz = %d", code)
	}

	// The API is mounted; an area that no part has plugged in yet says it is not built yet.
	if code, body := get(t, base+"/api/v1/system"); code != 200 || !strings.Contains(body, `"name":"any-agents"`) {
		t.Fatalf("system_get = %d %s", code, body)
	}
	code, body := get(t, base+"/api/v1/webhooks")
	var env struct {
		Error struct{ Code, Message string }
	}
	_ = json.Unmarshal([]byte(body), &env)
	if code != 503 || env.Error.Code != "unavailable" || env.Error.Message != "not built yet" {
		t.Fatalf("webhook_list = %d %s", code, body)
	}
	if code, _ := get(t, base+"/api/v1/nowhere"); code != 404 {
		t.Fatalf("unknown api path = %d", code)
	}

	// MCP lists the same operations.
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).
		Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: base + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := cs.ListTools(context.Background(), nil)
	_ = cs.Close()
	if err != nil || len(tools.Tools) != 84 {
		t.Fatalf("tools = %d, err %v", len(tools.Tools), err)
	}

	if err := stop(); err != nil {
		t.Fatalf("serve returned %v after shutdown", err)
	}
}

func TestServeRefusesHugeHeaders(t *testing.T) {
	base, _ := start(t)
	req, _ := http.NewRequest("GET", base+"/healthz", nil)
	req.Header.Set("X-Pad", strings.Repeat("a", 70<<10))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
		t.Fatalf("70 KiB of header = %d", resp.StatusCode)
	}
}
