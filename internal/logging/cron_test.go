package logging_test

import (
	"errors"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/tuxsu/lego-docker/internal/logging"
)

func TestCronAdapterPreservesPairsAndHandlesMalformedArguments(t *testing.T) {
	core, observed := observer.New(zap.DebugLevel)
	adapter := logging.CronLogger(zap.New(core))
	adapter.Info("next plan", "certificate", "example", "next", "tomorrow")
	adapter.Error(errors.New("task failed"), "retry", "attempt", 2, 17, "odd value", "unpaired")
	entries := observed.All()
	if len(entries) != 2 || entries[0].Level != zap.InfoLevel || entries[1].Level != zap.ErrorLevel {
		t.Fatalf("wrong cron levels: %v", entries)
	}
	first, second := entries[0].ContextMap(), entries[1].ContextMap()
	if first["certificate"] != "example" || first["next"] != "tomorrow" ||
		second["attempt"] != int64(2) || second["error"] != "task failed" ||
		second["invalid_key_2"] != int64(17) || second["invalid_value_2"] != "odd value" ||
		second["unpaired_key"] != "unpaired" {
		t.Fatalf("lost cron values: %v / %v", first, second)
	}
}
