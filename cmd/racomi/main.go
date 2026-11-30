// The optional CLI is a small, platform-independent client. It does not link
// the desktop runtime or independently open the application's data files.
package main

import (
	"context"
	"os"
	"os/signal"

	"racomi/internal/cli"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	os.Exit(cli.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
