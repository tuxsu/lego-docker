package manager_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tuxsu/lego-docker/internal/manager"
)

func TestDaemonCoalescesEventStormAndCancelsQueuedReconcile(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Scheduler.RunOnStart = false
	configuration.Scheduler.Retry.Enabled = false
	configuration.Docker.ReconcileInterval = time.Hour
	var lists, inflight, maximum atomic.Int32
	block := make(chan struct{})
	started := make(chan struct{}, 1)
	events := make(chan string)
	ready := make(chan struct{}, 1)
	var gated atomic.Bool
	var release sync.Once
	test.Cleanup(func() { release.Do(func() { close(block) }) })
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if strings.HasSuffix(request.URL.Path, "/events") {
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(http.StatusOK)
			writer.(http.Flusher).Flush()
			select {
			case ready <- struct{}{}:
			default:
			}
			for {
				select {
				case <-request.Context().Done():
					return true
				case message := <-events:
					_, _ = io.WriteString(writer, message)
					writer.(http.Flusher).Flush()
				}
			}
		}
		if request.URL.Path == "/v1.52/containers/json" {
			lists.Add(1)
			current := inflight.Add(1)
			defer inflight.Add(-1)
			for old := maximum.Load(); current > old && !maximum.CompareAndSwap(old, current); old = maximum.Load() {
			}
			if gated.Load() {
				select {
				case started <- struct{}{}:
				default:
				}
				select {
				case <-block:
				case <-request.Context().Done():
					return true
				}
			}
		}
		return false
	}
	clock := newClock()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	service := manager.New(configuration, nil)
	go func() { done <- service.Daemon(ctx, "", clock) }()
	test.Cleanup(cancel)
	clock.next(test)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		test.Fatal("daemon did not open event stream")
	}
	eventually(test, func() bool {
		statuses, err := service.Status(ctx, "example")
		return err == nil && statuses[0].Deployment.State == "success"
	})
	gated.Store(true)
	select {
	case events <- "{\"Type\":\"container\",\"Action\":\"start\"}\n":
	case <-time.After(10 * time.Second):
		test.Fatal("listener unavailable")
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		test.Fatal("reconcile did not start")
	}
	before := lists.Load()
	var storm strings.Builder
	for index := range 3000 {
		_, _ = fmt.Fprintf(&storm, "{\"Type\":\"container\",\"Action\":\"restart\",\"Actor\":{\"ID\":\"web\"},\"timeNano\":%d}\n", index+1)
	}
	select {
	case events <- storm.String():
	case <-time.After(10 * time.Second):
		test.Fatal("event storm blocked listener")
	}
	timer := time.NewTimer(100 * time.Millisecond)
	<-timer.C
	if maximum.Load() > 1 || lists.Load() != before {
		test.Fatalf("storm launched parallel reconciles: lists=%d before=%d maximum=%d", lists.Load(), before, maximum.Load())
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			test.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		test.Fatal("shutdown did not cancel active and pending reconcile")
	}
	after := lists.Load()
	release.Do(func() { close(block) })
	if after != before {
		test.Fatalf("queued work ran during shutdown: %d -> %d", before, after)
	}
}

func TestDaemonContinuesIndependentDeploymentFailuresWithoutLego(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Scheduler.RunOnStart = false
	configuration.Scheduler.Retry.Enabled = false
	configuration.Docker.WatchEvents = false
	configuration.Docker.ReconcileInterval = 60 * time.Millisecond
	trace := configuration.Certificates[0].Env["FIXTURE_TRACE"]
	before, _ := os.ReadFile(trace)
	var failed atomic.Int32
	var recovered atomic.Bool
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if !recovered.Load() && request.Method == http.MethodPut && strings.Contains(request.URL.Path, "/first/") {
			failed.Add(1)
			http.Error(writer, "permission denied", http.StatusForbidden)
			return true
		}
		return false
	}
	service := manager.New(configuration, nil)
	clock := newClock()
	stop := startDaemon(test, service, clock, "")
	clock.next(test)
	eventually(test, func() bool { return failed.Load() >= 6 })
	fixture.mutex.Lock()
	first, second := len(fixture.copies["first"]), len(fixture.copies["second"])
	fixture.mutex.Unlock()
	if first != 0 || second != 3 {
		test.Fatalf("independent failure damaged healthy idempotency: %d %d", first, second)
	}
	statuses, err := service.Status(context.Background(), "example")
	if err != nil || statuses[0].Deployment.State != "failed" {
		test.Fatalf("failed deployment reported success: %+v %v", statuses, err)
	}
	recovered.Store(true)
	eventually(test, func() bool {
		statuses, err := service.Status(context.Background(), "example")
		return err == nil && statuses[0].Deployment.State == "success"
	})
	stop()
	after, err := os.ReadFile(trace)
	if err != nil || string(after) != string(before) {
		test.Fatalf("failed deployment ran Lego: %q -> %q, %v", before, after, err)
	}
}

func TestDaemonEventsReconcileNewRestartedRebuiltAndMissedContainers(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Scheduler.RunOnStart = false
	configuration.Scheduler.Retry.Enabled = false
	configuration.Docker.ReconcileInterval = time.Hour
	configuration.Docker.ReconnectInterval = 100 * time.Millisecond
	trace := configuration.Certificates[0].Env["FIXTURE_TRACE"]
	before, _ := os.ReadFile(trace)
	var phase, connections, active atomic.Int32
	feed := make(chan string)
	ready := make(chan struct{}, 5)
	send := func(message string) {
		test.Helper()
		select {
		case feed <- message:
		case <-time.After(10 * time.Second):
			test.Fatal("event listener unavailable")
		}
	}
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		switch {
		case strings.HasSuffix(request.URL.Path, "/events"):
			connections.Add(1)
			active.Add(1)
			defer active.Add(-1)
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(http.StatusOK)
			writer.(http.Flusher).Flush()
			ready <- struct{}{}
			for {
				select {
				case <-request.Context().Done():
					return true
				case message := <-feed:
					if message == "" {
						return true
					}
					_, _ = fmt.Fprintln(writer, message)
					writer.(http.Flusher).Flush()
				}
			}
		case request.URL.Path == "/v1.52/containers/json":
			ids := []string{"first", "second"}
			if phase.Load() >= 1 {
				ids = append(ids, "new")
			}
			if phase.Load() >= 3 {
				ids[1] = "replacement"
			}
			if phase.Load() >= 4 {
				ids = append(ids, "missed")
			}
			_, _ = io.WriteString(writer, "[")
			for index, id := range ids {
				if index > 0 {
					_, _ = io.WriteString(writer, ",")
				}
				_, _ = fmt.Fprintf(writer, `{"Id":%q,"Labels":{"app":"web","managed":""}}`, id)
			}
			_, _ = io.WriteString(writer, "]")
			return true
		case phase.Load() >= 2 && request.URL.Path == "/v1.52/containers/first/json":
			_, _ = io.WriteString(writer, `{"Id":"first","State":{"Running":true,"StartedAt":"2026-11-30T02:00:00Z"}}`)
			return true
		}
		return false
	}
	clock := newClock()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- manager.New(configuration, nil).Daemon(ctx, "", clock) }()
	test.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				test.Error(err)
			}
		case <-time.After(10 * time.Second):
			test.Error("daemon retained event listener or worker")
		}
	})
	clock.next(test)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		test.Fatal("daemon did not open event stream")
	}
	copied := func(id string, count int) {
		test.Helper()
		eventually(test, func() bool {
			fixture.mutex.Lock()
			defer fixture.mutex.Unlock()
			return len(fixture.copies[id]) == count
		})
	}
	phase.Store(1)
	send(`{"Type":"container","Action":"start","Actor":{"ID":"new"},"timeNano":1}`)
	copied("new", 3)
	phase.Store(2)
	send(`{"Type":"container","Action":"restart","Actor":{"ID":"first"},"timeNano":2}`)
	copied("first", 6)
	phase.Store(3)
	send("{\"Type\":\"container\",\"Action\":\"die\",\"Actor\":{\"ID\":\"second\"},\"timeNano\":3}\n" +
		"{\"Type\":\"container\",\"Action\":\"destroy\",\"Actor\":{\"ID\":\"second\"},\"timeNano\":4}\n" +
		"{\"Type\":\"container\",\"Action\":\"start\",\"Actor\":{\"ID\":\"replacement\"},\"timeNano\":5}")
	copied("replacement", 3)
	send("")
	phase.Store(4)
	copied("missed", 3)
	if connections.Load() < 2 {
		test.Fatal("missing reconnect scan")
	}
	cancel()
	eventually(test, func() bool { return active.Load() == 0 })
	after, err := os.ReadFile(trace)
	if err != nil || string(after) != string(before) {
		test.Fatalf("events ran Lego: %q -> %q, %v", before, after, err)
	}
}

func eventually(test *testing.T, condition func() bool) {
	test.Helper()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if condition() {
			return
		}
		select {
		case <-deadline.C:
			test.Fatal("deployment did not converge")
		case <-ticker.C:
		}
	}
}

func TestDaemonPeriodicallyRepairsDriftWithoutRenewalOrEvents(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Scheduler.RunOnStart = false
	configuration.Docker.WatchEvents = false
	configuration.Docker.ReconcileInterval = 40 * time.Millisecond
	trace := configuration.Certificates[0].Env["FIXTURE_TRACE"]
	before, _ := os.ReadFile(trace)
	clock := newClock()
	stop := startDaemon(test, manager.New(configuration, nil), clock, "")
	clock.next(test)
	fixture.mutex.Lock()
	delete(fixture.remote["first"], "/tls/key.pem")
	fixture.mutex.Unlock()
	eventually(test, func() bool {
		fixture.mutex.Lock()
		defer fixture.mutex.Unlock()
		return len(fixture.copies["first"]) == 5 && len(fixture.copies["second"]) == 3
	})
	stop()
	after, err := os.ReadFile(trace)
	if err != nil || string(after) != string(before) {
		test.Fatalf("periodic deployment ran Lego: %q -> %q, %v", before, after, err)
	}
}
