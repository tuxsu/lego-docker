package cli_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tuxsu/lego-docker/internal/cli"
)

type stalledOutput struct {
	started     chan struct{}
	release     chan struct{}
	synced      chan struct{}
	startOnce   sync.Once
	releaseOnce sync.Once
	syncOnce    sync.Once
	syncCount   atomic.Int32
}

func (sink *stalledOutput) Write(data []byte) (int, error) {
	sink.startOnce.Do(func() { close(sink.started) })
	<-sink.release
	return len(data), nil
}

func (sink *stalledOutput) Sync() error {
	sink.syncCount.Add(1)
	sink.syncOnce.Do(func() { close(sink.synced) })
	return nil
}

func TestExecuteShutdownBudgetDoesNotFlushUnfinishedWork(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("CLI_TEST_TOKEN", "fixture-secret")
	t.Setenv("LOG_LEVEL", "")
	if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	sink := &stalledOutput{started: make(chan struct{}), release: make(chan struct{}), synced: make(chan struct{})}
	defer sink.releaseOnce.Do(func() { close(sink.release) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var diagnostics bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- cli.Execute(ctx, []string{"validate", "--config", filename}, sink, &diagnostics) }()
	select {
	case <-sink.started:
	case <-time.After(5 * time.Second):
		t.Fatal("command did not reach output")
	}
	begin := time.Now()
	cancel()
	select {
	case code := <-done:
		if code != 1 || time.Since(begin) < 29*time.Second ||
			!strings.Contains(diagnostics.String(), "shutdown exceeded 30s") {
			t.Errorf("shutdown code=%d elapsed=%s diagnostics=%q", code, time.Since(begin), diagnostics.String())
		}
	case <-time.After(32 * time.Second):
		t.Error("shutdown waited beyond the 30-second budget")
	}
	if sink.syncCount.Load() != 0 {
		t.Error("flushed while command was still running")
	}
	sink.releaseOnce.Do(func() { close(sink.release) })
	select {
	case <-sink.synced:
	case <-time.After(5 * time.Second):
		t.Fatal("released command did not finish cleanup")
	}
}

func TestExecuteShutdownBudgetWithBothStreamsBlocked(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "config.yaml")
	configuration := strings.ReplaceAll(source, "${CLI_TEST_TOKEN}", "fixture-secret")
	if err := os.WriteFile(filename, []byte(configuration), 0600); err != nil {
		t.Fatal(err)
	}
	sink := &stalledOutput{started: make(chan struct{}), release: make(chan struct{}), synced: make(chan struct{})}
	defer sink.releaseOnce.Do(func() { close(sink.release) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() { done <- cli.Execute(ctx, []string{"validate", "--config", filename}, sink, sink) }()
	select {
	case <-sink.started:
	case <-time.After(5 * time.Second):
		t.Fatal("command did not reach output")
	}
	cancel()
	select {
	case code := <-done:
		if code != 1 {
			t.Errorf("blocked-output shutdown returned %d", code)
		}
	case <-time.After(32 * time.Second):
		t.Error("timeout diagnostic blocked the lifecycle deadline")
	}
	if sink.syncCount.Load() != 0 {
		t.Error("flushed while both streams were blocked")
	}
	sink.releaseOnce.Do(func() { close(sink.release) })
	select {
	case <-sink.synced:
	case <-time.After(5 * time.Second):
		t.Fatal("released command did not finish cleanup")
	}
	select {
	case <-done:
	default:
	}
}
