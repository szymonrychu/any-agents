package cli

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-agents/internal/app"
	"github.com/szymonrychu/any-agents/internal/auth"
	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/httpapi"
)

func newServeCmd(d *deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the API, the MCP endpoint and the health probes",
		Long: "Serve /api/v1, /mcp, the web files, /healthz and /readyz; webhooks (WEBHOOK_LISTEN) and /metrics (METRICS_LISTEN) have listeners of their own.\n\n" +
			"AUTH_MODE is loopback (the default: every caller on this host is an administrator, so other listen addresses are refused) or oidc.\n\n" +
			"The service needs Postgres and kagent. Everything is set through the environment (" + brand.EnvPrefix + " prefix); the README has the table:\n" +
			"  DATABASE_URL or DATABASE_FILE, KAGENT_URL, KAGENT_CA, OWNER_ISSUER, OWNER_SUBJECT, AGENTS or AGENTSFILE, PUBLIC_URL,\n" +
			"  AUTH_*, WEBHOOK_LISTEN, KUBECONFIG, NAMESPACE, AGENT_NAMESPACE, MATRIX_*, START_PAUSED, LIMITS_* and RETENTION_*.\n" +
			"Wrong settings stop the start.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := load(cmd)
			if err != nil {
				return err
			}
			if err := auth.CheckBind(cfg.Listen, cfg.OIDC()); err != nil {
				return &ConfigError{Err: err}
			}
			if err := cfg.Require(); err != nil {
				return &ConfigError{Err: err}
			}
			return run(cmd.Context(), cmd, cfg, d)
		},
	}
	cmd.Flags().String("listen", "", "listen address (default 127.0.0.1:8080)")
	logFlags(cmd)
	return cmd
}

func logFlags(cmd *cobra.Command) {
	cmd.Flags().String("log-level", "", "debug, info, warn or error (default info)")
	cmd.Flags().String("log-format", "", "text or json (default text)")
}

func load(cmd *cobra.Command) (*config.Config, error) {
	flags := map[string]string{}
	for name := range config.FlagKeys {
		if f := cmd.Flags().Lookup(name); f != nil && f.Changed {
			flags[name] = f.Value.String()
		}
	}
	cfg, err := config.Load(os.Environ(), flags)
	if err != nil {
		return nil, &ConfigError{Err: err}
	}
	return cfg, nil
}

func logger(cmd *cobra.Command, cfg *config.Config) *slog.Logger {
	var level slog.Level
	_ = level.UnmarshalText([]byte(cfg.Log.Level))
	ho := &slog.HandlerOptions{Level: level}
	if cfg.Log.Format == "json" {
		return slog.New(slog.NewJSONHandler(cmd.ErrOrStderr(), ho))
	}
	return slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), ho))
}

func run(ctx context.Context, cmd *cobra.Command, cfg *config.Config, d *deps) error {
	if ctx == nil {
		ctx = context.Background()
	}
	log := logger(cmd, cfg)
	a, err := app.New(ctx, cfg, app.Options{Log: log})
	if err != nil {
		return err
	}
	defer a.Close()
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	a.Start(ctx)
	if d.onListen != nil {
		d.onListen(ln.Addr())
	}
	log.Info("listening", "addr", ln.Addr().String())
	// BaseContext ties every request, so every open stream, to ctx: a stop ends them at once.
	hs := httpapi.NewServer(a.Handler())
	hs.BaseContext = func(net.Listener) context.Context { return ctx }
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hs.Shutdown(shutdown); err != nil {
		_ = hs.Close()
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
