package logging_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/tuxsu/lego-docker/internal/logging"
)

type terminalSink struct {
	bytes.Buffer
}

func (*terminalSink) Fd() uintptr      { return ^uintptr(0) }
func (*terminalSink) IsTerminal() bool { return true }

func TestAutoColorUsesOutputTerminalAndJSONNeverHasANSI(t *testing.T) {
	for _, format := range []string{"console", "json", "text"} {
		t.Run(format, func(t *testing.T) {
			sink := &terminalSink{}
			settings := options()
			settings.Format, settings.Color = format, "auto"
			logger, _, err := logging.New(settings, sink, io.Discard, nil)
			if err != nil {
				t.Fatal(err)
			}
			logger.Info("output")
			if colored := strings.Contains(sink.String(), "\x1b["); colored != (format == "console") {
				t.Fatalf("format %s auto color = %v", format, colored)
			}
		})
	}
}

type brokenSink struct {
	writeError error
	syncError  error
}

func (sink *brokenSink) Write(data []byte) (int, error) { return 0, sink.writeError }
func (sink *brokenSink) Sync() error                    { return sink.syncError }

func TestWriteFailuresReachInternalStderrAndSync(t *testing.T) {
	failure := errors.New("writer known-secret failed")
	var internal bytes.Buffer
	logger, _, err := logging.New(options(), &brokenSink{writeError: failure, syncError: syscall.EINVAL}, &internal, []string{"known-secret"})
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("business")
	err = logger.Sync()
	if !errors.Is(err, failure) || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("lost write or nonstandard sink Sync failure: %v", err)
	}
	if internal.Len() == 0 || strings.Contains(internal.String(), "known-secret") || strings.Contains(err.Error(), "known-secret") {
		t.Fatal("internal write errors were dropped or unsafe")
	}
}

func TestInternalOutputSyncAndWriteFailuresAreReturned(t *testing.T) {
	writeFailure := errors.New("business failed")
	internalFailure := errors.New("diagnostic failed")
	logger, _, err := logging.New(options(),
		&brokenSink{writeError: writeFailure}, &brokenSink{writeError: internalFailure, syncError: syscall.ENOTTY}, nil)
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("entry")
	err = logger.Sync()
	if !errors.Is(err, writeFailure) || !errors.Is(err, internalFailure) || !errors.Is(err, syscall.ENOTTY) {
		t.Fatalf("internal errors were swallowed: %v", err)
	}
}

func TestEncodingSettingsAndCoreCheckScrubAllContext(t *testing.T) {
	for _, layout := range []string{"RFC3339", "RFC3339Nano", "2006/01/02 15:04"} {
		t.Run(layout, func(t *testing.T) {
			var output bytes.Buffer
			settings := options()
			settings.TimeFormat, settings.LevelCase = layout, "upper"
			settings.Caller, settings.Stacktrace = true, "error"
			logger, level, err := logging.New(settings, &output, io.Discard, []string{"known-secret"})
			if err != nil {
				t.Fatal(err)
			}
			child := logger.Named("known-secret").With(zap.String("api_key", "unlisted-value"),
				zap.String("known-secret", "context known-secret")).Named("worker")
			child.Debug("filtered")
			level.SetLevel(zap.DebugLevel)
			checked := child.Check(zap.ErrorLevel, "message known-secret")
			checked.Write(zap.Error(errors.New("error known-secret")), zap.ByteString("bytes", []byte("known-secret")),
				zap.String("url", "https://user:pass@host.test/path?secret=unknown"),
				zap.String("docker_host", "tcp://user:pass@host.test:2376"),
				zap.String("ssh_host", "ssh://user:pass@host.test/path?secret=unknown"))
			var entry map[string]any
			if err := json.Unmarshal(output.Bytes(), &entry); err != nil {
				t.Fatal(err)
			}
			actualLayout := layout
			switch layout {
			case "RFC3339":
				actualLayout = time.RFC3339
			case "RFC3339Nano":
				actualLayout = time.RFC3339Nano
			}
			if _, err := time.Parse(actualLayout, entry["time"].(string)); err != nil {
				t.Fatal(err)
			}
			if entry["level"] != "ERROR" || entry["service"] != "lego-manager" || entry["version"] == "" ||
				entry["logger"] != "[REDACTED].worker" || entry["caller"] == nil || entry["stacktrace"] == nil {
				t.Fatalf("missing encoder context: %v", entry)
			}
			for _, secret := range []string{"known-secret", "unlisted-value", "user:pass", "secret=unknown", "filtered"} {
				if strings.Contains(output.String(), secret) {
					t.Fatalf("unsafe output %q", secret)
				}
			}
		})
	}
}

func TestDynamicDescendantsConcurrentLoggingIsNotSampled(t *testing.T) {
	var output bytes.Buffer
	logger, level, err := logging.New(options(), &output, io.Discard, nil)
	if err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for range 8 {
		child := logger.Named("worker").With(zap.Bool("child", true))
		workers.Go(func() {
			for range 200 {
				child.Info("repeated")
			}
		})
	}
	workers.Wait()
	level.SetLevel(zapcore.ErrorLevel)
	logger.Info("filtered")
	if count := bytes.Count(output.Bytes(), []byte{'\n'}); count != 1600 || strings.Contains(output.String(), "filtered") {
		t.Fatalf("sampling, concurrency or filtering lost entries: %d", count)
	}
}

func TestWithNamespacesProtectLaterFieldsAndPreserveOrdinaryContext(t *testing.T) {
	var output bytes.Buffer
	logger, _, err := logging.New(options(), &output, io.Discard, []string{"known-secret"})
	if err != nil {
		t.Fatal(err)
	}
	logger.With(zap.Namespace("password")).With(zap.String("first", "unknown-one")).
		Info("protected namespace", zap.String("second", "unknown-two"))
	logger.With(zap.Namespace("ordinary")).With(zap.String("first", "visible")).
		Info("ordinary namespace", zap.String("second", "also visible"))
	if strings.Contains(output.String(), "unknown-one") || strings.Contains(output.String(), "unknown-two") {
		t.Fatal("namespace lost sensitivity across With or Write")
	}
	decoder := json.NewDecoder(&output)
	var protected, ordinary map[string]any
	if err := decoder.Decode(&protected); err != nil {
		t.Fatal(err)
	}
	if err := decoder.Decode(&ordinary); err != nil {
		t.Fatal(err)
	}
	context := ordinary["ordinary"].(map[string]any)
	if protected["password"] != "[REDACTED]" || context["first"] != "visible" || context["second"] != "also visible" {
		t.Fatalf("namespace context lost: %v / %v", protected, ordinary)
	}
}
