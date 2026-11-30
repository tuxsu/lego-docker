//go:build !windows

package logging

import (
	"os"
	"os/signal"
	"syscall"
)

func levelSignals() (<-chan os.Signal, func()) {
	requests := make(chan os.Signal, 1)
	signal.Notify(requests, syscall.SIGHUP)
	return requests, func() { signal.Stop(requests) }
}
