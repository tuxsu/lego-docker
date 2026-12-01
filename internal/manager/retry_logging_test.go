package manager_test

import (
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func TestDaemonRetryLogsMatchSavedAttemptsAndShareTaskContext(test *testing.T) {
	filename, _, _ := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
	configuration.Scheduler.Retry.Jitter = false
	core, entries := observer.New(zap.InfoLevel)
	service := manager.New(configuration, zap.New(core))
	clock := newClock()
	stop := retryDaemon(test, service, clock)
	first := clock.next(test)
	clock.advance(first, first.at)
	second := clock.next(test)
	stop()
	started := entries.FilterMessage("retry attempt started").All()
	finished := entries.FilterMessage("retry attempt completed").All()
	if len(started) != 2 || len(finished) != 2 {
		test.Fatalf("missing retry lifecycle: started=%d completed=%d", len(started), len(finished))
	}
	for index, entry := range finished {
		fields, start := entry.ContextMap(), started[index].ContextMap()
		next := first.at
		if index == 1 {
			next = second.at
		}
		if fields["attempts"] != uint64(index+1) || fields["phase"] != "certificate" ||
			fields["result"] != "failed" || fields["classification"] != "transient" ||
			fields["next_retry"] != next || fields["certificate"] != "example" ||
			fields["task_id"] == "" || fields["task_id"] != start["task_id"] {
			test.Fatalf("retry lifecycle does not describe saved outcome: %v", fields)
		}
	}
	if started[0].ContextMap()["task_id"] == started[1].ContextMap()["task_id"] {
		test.Fatal("separate attempts reused a task ID")
	}
}
