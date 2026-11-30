package logging

import (
	"context"
	"os"
	"sync"

	"go.uber.org/zap"
)

func WatchLevel(ctx context.Context, logger *zap.Logger, level zap.AtomicLevel, load func() (string, error), requests <-chan os.Signal) func() {
	stopSignals := func() {}
	if requests == nil {
		requests, stopSignals = levelSignals()
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case _, open := <-requests:
				if !open {
					return
				}
				value, err := load()
				parsed, parseErr := zap.ParseAtomicLevel(value)
				if err != nil || parseErr != nil {
					logger.Warn("log level reload rejected")
					continue
				}
				level.SetLevel(parsed.Level())
				logger.Info("log level updated", zap.String("log_level", parsed.String()))
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			stopSignals()
			cancel()
			<-done
		})
	}
}
