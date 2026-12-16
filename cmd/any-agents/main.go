// Command any-agents is the single binary of the service.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/szymonrychu/any-agents/internal/cli"
	"github.com/szymonrychu/any-agents/internal/gitgate"
)

func main() {
	gitgate.HookMain() // git runs this binary as the hook of the push gate
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := cli.NewRootCmd().ExecuteContext(ctx)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
	os.Exit(cli.ExitCode(err))
}
