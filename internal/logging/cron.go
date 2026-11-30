package logging

import (
	"fmt"

	"github.com/robfig/cron/v3"
	"go.uber.org/zap"
)

func CronLogger(logger *zap.Logger) cron.Logger { return cronLogger{logger.Named("cron")} }

type cronLogger struct{ logger *zap.Logger }

func (adapter cronLogger) Info(message string, keysAndValues ...any) {
	adapter.logger.Info(message, cronFields(keysAndValues)...)
}

func (adapter cronLogger) Error(err error, message string, keysAndValues ...any) {
	adapter.logger.Error(message, append(cronFields(keysAndValues), zap.Error(err))...)
}

func cronFields(values []any) []zap.Field {
	fields := make([]zap.Field, 0, (len(values)+1)/2)
	for index := 0; index < len(values); index += 2 {
		if index+1 == len(values) {
			fields = append(fields, zap.Any("unpaired_key", values[index]))
		} else if key, ok := values[index].(string); ok {
			fields = append(fields, zap.Any(key, values[index+1]))
		} else {
			fields = append(fields, zap.Any(fmt.Sprintf("invalid_key_%d", index), values[index]),
				zap.Any(fmt.Sprintf("invalid_value_%d", index), values[index+1]))
		}
	}
	return fields
}
