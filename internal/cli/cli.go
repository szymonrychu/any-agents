// Package cli is the command line: serve, gate and version.
package cli

import (
	"errors"
	"fmt"
	"net"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-agents/internal/brand"
)

// ConfigError is a configuration problem; the process exits with 78.
type ConfigError struct{ Err error }

func (e *ConfigError) Error() string { return e.Err.Error() }
func (e *ConfigError) Unwrap() error { return e.Err }

// UsageError is a wrong command line; the process exits with 2.
type UsageError struct{ Err error }

func (e *UsageError) Error() string { return e.Err.Error() }
func (e *UsageError) Unwrap() error { return e.Err }

// ExitCode maps an error to the exit status: 0, 2 usage, 78 config, 1 anything else.
func ExitCode(err error) int {
	var ce *ConfigError
	var ue *UsageError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ue):
		return 2
	case errors.As(err, &ce):
		return 78
	}
	return 1
}

type deps struct {
	onListen func(net.Addr)
}

// Option changes the root command, for tests.
type Option func(*deps)

// WithOnListen calls f with the bound address once serve or gate listens (tests use it
// to find the port of ":0").
func WithOnListen(f func(net.Addr)) Option { return func(d *deps) { d.onListen = f } }

// NewRootCmd returns the command tree.
func NewRootCmd(opts ...Option) *cobra.Command {
	d := &deps{}
	for _, o := range opts {
		o(d)
	}
	root := &cobra.Command{Use: brand.Name, SilenceUsage: true, SilenceErrors: true}
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return &UsageError{Err: err} })
	root.AddCommand(newServeCmd(d), newGateCmd(d), &cobra.Command{
		Use: "version", Short: "Print the version", Args: cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), brand.Name, brand.Version)
		},
	})
	return root
}
