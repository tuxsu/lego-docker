package logging

import (
	"context"
	"crypto/rand"
	"time"

	"go.uber.org/zap"
)

type taskLoggerKey struct{}

func Task(ctx context.Context, logger *zap.Logger, operation, certificate string, fields ...zap.Field) (context.Context, *zap.Logger, func(*error)) {
	if parent, ok := ctx.Value(taskLoggerKey{}).(*zap.Logger); ok {
		logger = parent
	} else {
		logger = logger.With(zap.String("task_id", rand.Text()))
	}
	logger = logger.With(zap.String("operation", operation), zap.String("certificate", certificate)).With(fields...)
	started := time.Now()
	logger.Info("task started")
	return context.WithValue(ctx, taskLoggerKey{}, logger), logger, func(result *error) {
		recovered := recover()
		completion := []zap.Field{zap.Bool("success", *result == nil && recovered == nil), zap.Duration("duration", time.Since(started))}
		if *result != nil || recovered != nil {
			completion = append(completion, zap.String("failure_stage", operation))
		}
		logger.Info("task completed", completion...)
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
