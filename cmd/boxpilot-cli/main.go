package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/BillBlueInnit/boxpilot-cli/internal/cli"
)

var version = "dev"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Execute(ctx, version)
	cancel()
	os.Exit(code)
}
