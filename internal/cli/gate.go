package cli

import (
	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-agents/internal/app"
	"github.com/szymonrychu/any-agents/internal/brand"
)

func newGateCmd(d *deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gate",
		Short: "Run the git gate between the agents and the forges",
		Long: "Serve git to the agents (GATE_LISTEN), the signed reads of the server (GATE_INTERNAL_LISTEN), and /metrics, /healthz and /readyz (METRICS_LISTEN).\n" +
			"Exactly one gate runs per database and data directory; it ends with an error when another one has taken over.\n\n" +
			"It needs the environment (" + brand.EnvPrefix + " prefix): DATABASE_URL or DATABASE_FILE, KAGENT_URL, KAGENT_CA, GATE_DIR, GATE_KEY, GATE_CA,\n" +
			"KUBECONFIG and NAMESPACE.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := load(cmd)
			if err != nil {
				return err
			}
			if err := cfg.RequireGate(); err != nil {
				return &ConfigError{Err: err}
			}
			log := logger(cmd, cfg)
			g, err := app.NewGate(cmd.Context(), cfg, app.Options{Log: log})
			if err != nil {
				return err
			}
			defer g.Close()
			if d.onListen != nil {
				d.onListen(g.GitAddr())
			}
			log.Info("listening", "git", g.GitAddr().String(), "internal", g.InternalAddr().String())
			return g.Run(cmd.Context())
		},
	}
	logFlags(cmd)
	return cmd
}
