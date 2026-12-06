// Command docmind is the DocMind server, worker, MCP server and administration CLI.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"docmind/server/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Run(ctx, cli.DefaultEnv(), os.Args[1:])
	stop()
	os.Exit(code)
}
