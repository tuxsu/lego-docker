package logging

import (
	"context"
	"crypto/rand"
	"time"

	"go.uber.org/zap"
)

type taskLoggerKey struct{}

func Task(ctx context.Context, logger *zap.Logger, operation, certificate string) (context.Context, *zap.Logger, func(*error)) {
	if parent, ok := ctx.Value(taskLoggerKey{}).(*zap.Logger); ok {
		logger = parent
	} else {
		logger = logger.With(zap.String("task_id", rand.Text()))
	}
	logger = logger.With(zap.String("operation", operation), zap.String("certificate", certificate))
	started := time.Now()
	logger.Info("task started")
	return context.WithValue(ctx, taskLoggerKey{}, logger), logger, func(result *error) {
		recovered := recover()
		logger.Info("task completed", zap.Bool("success", *result == nil && recovered == nil), zap.Duration("duration", time.Since(started)))
		if recovered != nil {
			panic(recovered)
		}
	}
}

func FromContext(ctx context.Context, fallback *zap.Logger) *zap.Logger {
	if logger, ok := ctx.Value(taskLoggerKey{}).(*zap.Logger); ok {
		return logger
	}
	return fallback
}
