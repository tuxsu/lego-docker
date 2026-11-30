package logging

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"lego-manager/internal/config"
	"lego-manager/internal/version"
)

func New(options config.Logging, output, errorOutput io.Writer, secrets []string) (*zap.Logger, zap.AtomicLevel, error) {
	if err := options.Validate(); err != nil {
		return nil, zap.AtomicLevel{}, err
	}
	if output == nil {
		output = os.Stdout
	}
	if errorOutput == nil {
		errorOutput = os.Stderr
	}
	level, err := zap.ParseAtomicLevel(options.Level)
	if err != nil {
		return nil, zap.AtomicLevel{}, fmt.Errorf("invalid log level")
	}
	encoderConfig := zap.NewProductionEncoderConfig()
	encoderConfig.TimeKey = "time"
	encoderConfig.EncodeTime = zapcore.TimeEncoderOfLayout(timeLayout(options.TimeFormat))
	if !options.Name {
		encoderConfig.NameKey = ""
	}
	encoderConfig.EncodeLevel = zapcore.LowercaseLevelEncoder
	if options.LevelCase == "upper" {
		encoderConfig.EncodeLevel = zapcore.CapitalLevelEncoder
	}
	if options.Format != "json" && options.Format != "text" && options.Color == "always" {
		encoderConfig.EncodeLevel = zapcore.LowercaseColorLevelEncoder
		if options.LevelCase == "upper" {
			encoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
		}
	}
	var encoder zapcore.Encoder = zapcore.NewConsoleEncoder(encoderConfig)
	if options.Format == "json" {
		encoder = zapcore.NewJSONEncoder(encoderConfig)
	}
	core := &redactingCore{
		core:     zapcore.NewCore(encoder, zapcore.Lock(&outputSyncer{writer: output}), level),
		redactor: newRedactor(secrets), options: options,
	}
	loggerOptions := []zap.Option{zap.ErrorOutput(zapcore.Lock(&outputSyncer{writer: errorOutput}))}
	if options.Caller {
		loggerOptions = append(loggerOptions, zap.AddCaller())
	}
	if options.Stacktrace != "none" {
		stackLevel, _ := zapcore.ParseLevel(options.Stacktrace)
		loggerOptions = append(loggerOptions, zap.AddStacktrace(stackLevel))
	}
	logger := zap.New(core, loggerOptions...).With(zap.String("service", "lego-manager"), zap.String("version", version.Version))
	return logger, level, nil
}

func timeLayout(value string) string {
	switch value {
	case "RFC3339":
		return time.RFC3339
	case "RFC3339Nano":
		return time.RFC3339Nano
	default:
		return value
	}
}

type outputSyncer struct {
	writer io.Writer
}

func (output *outputSyncer) Write(data []byte) (int, error) {
	return output.writer.Write(data)
}

func (output *outputSyncer) Sync() error {
	syncer, ok := output.writer.(interface{ Sync() error })
	if !ok {
		return nil
	}
	err := syncer.Sync()
	if (output.writer == os.Stdout || output.writer == os.Stderr) && (errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTTY)) {
		return nil
	}
	return err
}
