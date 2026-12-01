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

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/version"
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
	if options.Format == "console" && (options.Color == "always" || options.Color == "auto" && isTerminal(output)) {
		encoderConfig.EncodeLevel = zapcore.LowercaseColorLevelEncoder
		if options.LevelCase == "upper" {
			encoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
		}
	}
	var encoder zapcore.Encoder = zapcore.NewConsoleEncoder(encoderConfig)
	if options.Format == "json" {
		encoder = zapcore.NewJSONEncoder(encoderConfig)
	}
	internal := zapcore.Lock(&outputSyncer{writer: errorOutput})
	core := &redactingCore{
		core:     zapcore.NewCore(encoder, zapcore.Lock(&outputSyncer{writer: output}), level),
		redactor: newRedactor(secrets), options: options,
		internal: internal,
	}
	loggerOptions := []zap.Option{zap.ErrorOutput(internal)}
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
	writer     io.Writer
	writeError error
}

func (output *outputSyncer) Write(data []byte) (int, error) {
	written, err := output.writer.Write(data)
	if written != len(data) && err == nil {
		err = io.ErrShortWrite
	}
	if err != nil && output.writeError == nil {
		output.writeError = err
	}
	return written, err
}

func (output *outputSyncer) Sync() error {
	syncer, ok := output.writer.(interface{ Sync() error })
	if !ok {
		return output.writeError
	}
	err := syncer.Sync()
	if (output.writer == os.Stdout || output.writer == os.Stderr) && (errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTTY)) {
		err = nil
	}
	return errors.Join(output.writeError, err)
}

func isTerminal(output io.Writer) bool {
	if terminal, ok := output.(interface{ IsTerminal() bool }); ok {
		return terminal.IsTerminal()
	}
	if file, ok := output.(interface{ Fd() uintptr }); ok {
		return terminalDescriptor(file.Fd())
	}
	return false
}
