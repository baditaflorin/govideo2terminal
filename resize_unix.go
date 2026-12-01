//go:build unix

package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// watchResize calls notify each time the terminal's size may have changed,
// until ctx is done.
func watchResize(ctx context.Context, notify func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGWINCH)
	go func() {
		defer signal.Stop(ch)
		for {
			select {
			case <-ch:
				notify()
			case <-ctx.Done():
				return
			}
		}
	}()
}
