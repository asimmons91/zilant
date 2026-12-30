//go:build !windows

package main

import (
	"context"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
)

func setupPlatformSignals(cancel context.CancelFunc) (*atomic.Int32, func()) {
	// Make broken stdout pipes observable as EPIPE so CLI can exit 0 quietly.
	signal.Ignore(syscall.SIGPIPE)
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	code := &atomic.Int32{}
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-ch:
			if sig == syscall.SIGTERM {
				code.Store(143)
			} else {
				code.Store(130)
			}
			cancel()
		case <-done:
		}
	}()
	stop := func() {
		signal.Stop(ch)
		close(done)
	}
	return code, stop
}
