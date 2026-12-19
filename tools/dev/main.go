// Command dev runs the whole service on this machine for work on the frontend: a fake kagent, a
// throwaway Postgres, a local Kubernetes API server, and the push gate with a forge in a temporary
// folder, with something to see in each area.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/app"
	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/forgecalls"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

func main() {
	gitgate.HookMain()
	listen := flag.String("listen", "127.0.0.1:8080", "address of the API, MCP and web files")
	hooks := flag.String("webhook-listen", "127.0.0.1:8081", "address of the webhooks")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *listen, *hooks, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "dev:", err)
		os.Exit(1)
	}
}

// tb lets the fakes of the tests run in a program.
type tb struct {
	testing.TB
	ctx      context.Context
	cleanups []func()
}

type failure struct{ err error }

func (t *tb) Helper()                        {}
func (t *tb) Context() context.Context       { return t.ctx }
func (t *tb) Cleanup(f func())               { t.cleanups = append(t.cleanups, f) }
func (t *tb) Fatal(args ...any)              { panic(failure{errors.New(fmt.Sprint(args...))}) }
func (t *tb) Fatalf(format string, a ...any) { panic(failure{fmt.Errorf(format, a...)}) }
func (t *tb) Error(args ...any)              { fmt.Fprintln(os.Stderr, args...) }
func (t *tb) Errorf(format string, a ...any) { fmt.Fprintf(os.Stderr, format+"\n", a...) }

func (t *tb) TempDir() string {
	dir, err := os.MkdirTemp("", "any-agents-dev-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func (t *tb) close() {
	for i := len(t.cleanups) - 1; i >= 0; i-- {
		t.cleanups[i]()
	}
}

func run(ctx context.Context, listen, hooks string, out io.Writer) (err error) {
	t := &tb{ctx: ctx}
	defer t.close()
	defer func() {
		if f, ok := recover().(failure); ok {
			err = f.err
		}
	}()
	stopKube, err := kubetest.Start()
	if err != nil {
		return err
	}
	t.Cleanup(func() { _ = stopKube() })
	url, err := database(ctx, t)
	if err != nil {
		return err
	}
	fake := fakekagent.New(t)
	demoAgents(fake)
	ns := kubetest.Namespace(t)

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	g, err := startGate(ctx, t, fake, url, ns, log)
	if err != nil {
		return err
	}
	cfg, err := config.Load(append(settings(url, fake.URL, ns, listen, hooks), brand.EnvPrefix+"GATE_URL=http://"+g.InternalAddr().String(), brand.EnvPrefix+"GATE_KEY="+gateKey), nil)
	if err != nil {
		return err
	}
	g.proposals()
	a, err := app.New(ctx, cfg, app.Options{Log: log, Kubernetes: kubetest.Config(t),
		ForgeGate: func(real forgecalls.Gate) forgecalls.Gate { return forgeHeads{Gate: real, forge: g.forge} }})
	if err != nil {
		return err
	}
	defer a.Close()
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	a.Start(ctx)
	srv := &http.Server{Handler: a.Handler(), ReadHeaderTimeout: 10 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close() }()

	d := demo{forge: a.Forge(), base: "http://" + ln.Addr().String(), hooks: "http://" + a.WebhookAddr().String(), kube: kubetest.Config(t), ns: ns, gate: g}
	if err := d.fill(ctx); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("fill: %w", err)
	}
	_, _ = fmt.Fprintf(out, "any-agents for development: %s (webhooks %s). Ctrl-C stops everything.\n", d.base, d.hooks)
	<-ctx.Done()
	return nil
}

func settings(database, kagent, ns, listen, hooks string) []string {
	var env []string
	for k, v := range map[string]string{
		"DATABASE_URL": database, "KAGENT_URL": kagent, "OWNER_ISSUER": "https://id.example.com", "OWNER_SUBJECT": "owner",
		"AGENTS":       `{"agents/reviewer":{"template":"agents/dev"},"agents/implementor":{"template":"agents/dev"},"agents/chat":{"template":"agents/dev"}}`,
		"LIMITS_AGENT": `{"agents/implementor":1}`, "LIMITS_POLL": "1s", "LIMITS_QUIET": "1s", "LIMITS_MAX": "2s", "LIMITS_SILENT": "24h",
		"FORGE_SERVICE_ACCOUNTS": "dev/proxy", "FORGE_LISTEN": "127.0.0.1:0", "LISTEN": listen, "METRICS_LISTEN": "", "WEBHOOK_LISTEN": hooks, "NAMESPACE": ns, "AGENT_NAMESPACE": "agents", "SECRET_DISCOVERY_NAMESPACES": ns,
	} {
		env = append(env, brand.EnvPrefix+k+"="+v)
	}
	return env
}

// database is a throwaway one, or the empty one of DATABASE_URL: runs of a database in use must not reach the fake.
func database(ctx context.Context, t *tb) (string, error) {
	url := os.Getenv(brand.EnvPrefix + "DATABASE_URL")
	if url == "" {
		return storetest.EmptyURL(t), nil
	}
	pool, err := store.Open(ctx, url)
	if err != nil {
		return "", errors.New("the database of DATABASE_URL does not answer")
	}
	defer pool.Close()
	var tables int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema()").Scan(&tables); err != nil {
		return "", err
	}
	if tables > 0 {
		return "", errors.New("the database of DATABASE_URL is not empty: give an empty one, or none")
	}
	return url, nil
}
