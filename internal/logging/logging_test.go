package logging_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/logging"
)

func options() config.Logging {
	return config.Logging{
		Level: "info", Format: "json", Color: "never", TimeFormat: "RFC3339",
		LevelCase: "lower", Name: true, Stacktrace: "none", CommandOutput: true, MaxLineBytes: 64,
	}
}

func TestLineWriterDrainsOversizedLinesAndFlushesTail(t *testing.T) {
	var output bytes.Buffer
	logger, _, err := logging.New(options(), &output, &output, []string{"known-secret"})
	if err != nil {
		t.Fatal(err)
	}
	writer := logging.NewLineWriter(logger, "stderr")
	for _, piece := range []string{"known-", "secret\n", strings.Repeat("x", 1<<20), "\nlast tail"} {
		written, err := io.WriteString(writer, piece)
		if err != nil || written != len(piece) {
			t.Fatalf("stream did not drain: wrote=%d, err=%v", written, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "known-secret") || !strings.Contains(output.String(), "last tail") ||
		!strings.Contains(output.String(), `"stream":"stderr"`) || !strings.Contains(output.String(), `"truncated":true`) ||
		output.Len() > 2048 {
		t.Fatal("stream redaction, truncation, or final flush failed")
	}
}

func TestInjectedLoggerRedactsChildContextAndSharesDynamicLevel(t *testing.T) {
	var output bytes.Buffer
	logger, level, err := logging.New(options(), &output, &output, []string{"known-secret", "longer-known-secret"})
	if err != nil {
		t.Fatal(err)
	}
	child := logger.Named("worker").With(zap.String("context", "known-secret"), zap.String("password", "unlisted-password"))
	child.Debug("filtered")
	level.SetLevel(zap.DebugLevel)
	child.Debug("contains longer-known-secret", zap.Error(errors.New("known-secret")),
		zap.Any("nested", map[string]any{"authorization": "Bearer unknown-secret", "message": "known-secret"}),
		zap.String("url", "https://user:pass@host.test/path?token=unknown-token"),
	)
	if err := logger.Sync(); err != nil {
		t.Fatal(err)
	}
	text := output.String()
	for _, secret := range []string{"known-secret", "unlisted-password", "unknown-secret", "unknown-token", "user:pass", "filtered"} {
		if strings.Contains(text, secret) {
			t.Fatalf("sensitive or filtered value escaped: %q", secret)
		}
	}
	var entry map[string]any
	if err := json.Unmarshal(output.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["level"] != "debug" || entry["logger"] != "worker" || entry["context"] != "[REDACTED]" {
		t.Fatalf("unexpected log entry %v", entry)
	}
}

type flushSink struct {
	bytes.Buffer
	failure error
	flushes int
}

func (sink *flushSink) Sync() error {
	sink.flushes++
	return sink.failure
}

func TestSyncFlushesAndReturnsSafeErrorWithoutLosingCause(t *testing.T) {
	failure := errors.New("sink error includes known-secret")
	sink := &flushSink{failure: failure}
	settings := options()
	settings.Format = "text"
	settings.Color = "always"
	logger, _, err := logging.New(settings, sink, io.Discard, []string{"known-secret"})
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("console message")
	err = logger.Sync()
	if !errors.Is(err, failure) || sink.flushes != 1 {
		t.Fatal("Sync must flush and retain the sink error cause")
	}
	if strings.Contains(err.Error(), "known-secret") || strings.Contains(sink.String(), "\x1b[") || !strings.Contains(sink.String(), "console message") {
		t.Fatal("text color or Sync error redaction failed")
	}
}
