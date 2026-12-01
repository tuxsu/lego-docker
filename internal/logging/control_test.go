package logging_test

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/tuxsu/lego-docker/internal/logging"
)

func TestLevelControlChangesDescendantsRejectsInvalidAndStops(t *testing.T) {
	level := zap.NewAtomicLevelAt(zap.InfoLevel)
	core, observed := observer.New(level)
	logger := zap.New(core)
	child := logger.Named("child").With(zap.String("certificate", "example"))
	requests := make(chan os.Signal)
	loaded := make(chan struct{})
	var calls atomic.Int32
	stop := logging.WatchLevel(context.Background(), logger, level, func() (string, error) {
		current := calls.Add(1)
		defer func() { loaded <- struct{}{} }()
		switch current {
		case 1:
			return "debug", nil
		case 2:
			return "not-a-level", nil
		default:
			return "", errors.New("read failed")
		}
	}, requests)
	defer stop()
	for range 3 {
		requests <- os.Interrupt
		<-loaded
		deadline := time.Now().Add(time.Second)
		for !child.Core().Enabled(zap.DebugLevel) {
			if time.Now().After(deadline) {
				t.Fatal("shared level did not update")
			}
			time.Sleep(time.Millisecond)
		}
		child.Debug("descendant")
	}
	stop()
	if level.Level() != zap.DebugLevel || observed.FilterMessage("descendant").Len() != 3 ||
		observed.FilterMessage("log level reload rejected").Len() != 2 {
		t.Fatalf("wrong level or control events: %v", observed.All())
	}
}
