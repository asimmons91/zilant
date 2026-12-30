// Command zilant is the Zilant static analysis CLI binary.
package main

import (
	"context"
	"os"
	"sync/atomic"

	"github.com/asimmons91/zilant/internal/cli"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigCode, stop := setupPlatformSignals(cancel)
	defer stop()
	opts := cli.RunOptions{
		Args:         args,
		Stdin:        os.Stdin,
		Stdout:       os.Stdout,
		Stderr:       os.Stderr,
		Context:      ctx,
		CancelExit:   130,
		Capabilities: detectTerminalCapabilities(os.Stdout, os.Stderr),
	}
	code := cli.Run(opts)
	if sc := sigCode.Load(); sc != 0 && code == opts.CancelExit {
		return int(sc)
	}
	return code
}

var _ atomic.Int32
