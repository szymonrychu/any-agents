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
)

func newServeCmd(d *deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the API, the MCP endpoint and the health probes",
		Long: "Serve /api/v1, /mcp, /healthz and /readyz; /metrics is on its own listener (METRICS_LISTEN, default 127.0.0.1:9090, empty switches it off).\n\n" +
			"Without authentication every loopback caller acts as a local administrator, so a listen address that is not loopback is refused.\n\n" +
			"The service needs Postgres and kagent, set through the environment (" + brand.EnvPrefix + " prefix) because some of it is secret:\n" +
			"  DATABASE_URL or DATABASE_FILE (a file that holds the URL), KAGENT_URL, KAGENT_CA, OWNER_ISSUER, OWNER_SUBJECT,\n" +
			"  AGENTS (JSON: agent to template and pool) or AGENTSFILE, LIMITS_* and RETENTION_*.\n" +
			"Without a database it refuses to start.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			flags := map[string]string{}
			for name := range config.FlagKeys {
				if cmd.Flags().Changed(name) {
					flags[name], _ = cmd.Flags().GetString(name)
				}
			}
			cfg, err := config.Load(os.Environ(), flags)
			if err != nil {
				return &ConfigError{Err: err}
			}
			if err := auth.CheckBind(cfg.Listen, false); err != nil {
				return &ConfigError{Err: err}
			}
			if err := cfg.Require(); err != nil {
				return &ConfigError{Err: err}
			}
			return run(cmd.Context(), cmd, cfg, d)
		},
	}
	cmd.Flags().String("listen", "", "listen address (default 127.0.0.1:8080)")
	cmd.Flags().String("log-level", "", "debug, info, warn or error (default info)")
	cmd.Flags().String("log-format", "", "text or json (default text)")
	return cmd
}

func run(ctx context.Context, cmd *cobra.Command, cfg *config.Config, d *deps) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var level slog.Level
	_ = level.UnmarshalText([]byte(cfg.Log.Level))
	ho := &slog.HandlerOptions{Level: level}
	var h slog.Handler = slog.NewTextHandler(cmd.ErrOrStderr(), ho)
	if cfg.Log.Format == "json" {
		h = slog.NewJSONHandler(cmd.ErrOrStderr(), ho)
	}
	log := slog.New(h)

	a, err := app.New(ctx, cfg, app.Options{Auth: auth.Loopback{}, Identity: auth.Loopback{}, Log: log})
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
	hs := &http.Server{Handler: a.Handler(), ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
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
