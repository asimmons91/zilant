//go:build windows

package main

import (
	"context"
	"os"
	"os/signal"
	"sync/atomic"
)

func setupPlatformSignals(cancel context.CancelFunc) (*atomic.Int32, func()) {
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, os.Interrupt)
	code := &atomic.Int32{}
	done := make(chan struct{})
	go func() {
		select {
		case <-ch:
			code.Store(130)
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
