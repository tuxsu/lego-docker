package manager_test

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tuxsu/lego-docker/internal/cli"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/manager"
	"github.com/tuxsu/lego-docker/internal/storage"
)

func retryStatus(test *testing.T, service *manager.Manager, phase string) map[string]any {
	test.Helper()
	statuses, _ := service.Status(context.Background(), "example")
	if len(statuses) != 1 || statuses[0].Schedule.Last == nil {
		test.Fatalf("missing saved schedule: %+v", statuses)
	}
	data, err := json.Marshal(statuses[0].Schedule.Last)
	if err != nil {
		test.Fatal(err)
	}
	var state map[string]any
	if err := json.Unmarshal(data, &state); err != nil {
		test.Fatal(err)
	}
	retry, _ := state[phase+"_retry"].(map[string]any)
	return retry
}

func TestDaemonRetrySettingsAndBoundedContinuousBackoff(test *testing.T) {
	for _, scenario := range []string{"disabled", "continuous", "jitter"} {
		test.Run(scenario, func(test *testing.T) {
			filename, directory, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
			configuration.Scheduler.Retry = config.Retry{
				Enabled: scenario != "disabled", InitialInterval: 10 * time.Second, MaxInterval: 25 * time.Second,
				Multiplier: 2, Jitter: scenario == "jitter", MaxAttempts: 0,
			}
			service := manager.New(configuration, nil)
			clock := newClock()
			stop := retryDaemon(test, service, clock)
			request := clock.next(test)
			if scenario == "disabled" {
				retry := retryStatus(test, service, "certificate")
				if request.at.Hour() != 0 || retry["classification"] != "disabled" || retry["next_retry"] != nil {
					test.Fatalf("disabled retries still scheduled: %s %+v", request.at, retry)
				}
				return
			}
			for attempt := 1; attempt <= 5; attempt++ {
				base := min(25*time.Second, 10*time.Second*time.Duration(1<<(attempt-1)))
				delay := request.at.Sub(clock.Now())
				if scenario == "continuous" && delay != base || scenario == "jitter" && (delay < base/2 || delay > base) {
					test.Fatalf("attempt %d delay %s outside capped interval %s", attempt, delay, base)
				}
				if attempt < 5 {
					clock.advance(request, request.at)
					request = clock.next(test)
				}
			}
			data, _ := os.ReadFile(trace)
			state, _ := os.ReadFile(filepath.Join(directory, "state", "example", "scheduler.json"))
			if string(data) != "xxxxx" || len(state) > 4096 {
				test.Fatalf("continuous retry grew task history: trace %q state bytes %d", data, len(state))
			}
			if scenario == "jitter" {
				stop()
				retryDaemon(test, manager.New(configuration, nil), clock)
				if restored := clock.next(test); !restored.at.Equal(request.at) {
					test.Fatalf("restart changed persisted jitter: %s vs %s", restored.at, request.at)
				}
			}
		})
	}
}

func TestDaemonRetryRecoversNativeAfterPublicationFailure(test *testing.T) {
	filename, directory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Scheduler.Retry.Jitter = false
	path := filepath.Join(directory, "certificates", "example", "fullchain.pem")
	if err := os.MkdirAll(path, 0700); err != nil {
		test.Fatal(err)
	}
	service := manager.New(configuration, nil)
	clock := newClock()
	stop := retryDaemon(test, service, clock)
	request := clock.next(test)
	if retry := retryStatus(test, service, "certificate"); retry["result"] != "failed" || retry["next_retry"] == nil {
		test.Fatalf("publication failure not queued: %+v", retry)
	}
	if err := os.Remove(path); err != nil {
		test.Fatal(err)
	}
	clock.advance(request, request.at)
	clock.next(test)
	if data, _ := os.ReadFile(trace); string(data) != "x" {
		test.Fatalf("publication retry requested another certificate: %q", data)
	}
	if retry := retryStatus(test, service, "certificate"); retry["result"] != "success" || retry["attempts"] != float64(2) {
		test.Fatalf("native recovery not recorded: %+v", retry)
	}
	if _, err := service.Snapshot(context.Background(), "example"); err != nil {
		test.Fatalf("recovered outputs are invalid: %v", err)
	}
	stop()
}

func TestDaemonPermanentMaterialFailureResumesOnlyAfterRepair(test *testing.T) {
	filename, directory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	policy := configuration.Certificates[0]
	native := filepath.Join(lego.NativePath(directory, policy), "certificates")
	if err := os.MkdirAll(native, 0700); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(native, "example.ec256.crt"), []byte("broken"), 0600); err != nil {
		test.Fatal(err)
	}
	service := manager.New(configuration, nil)
	clock := newClock()
	stop := retryDaemon(test, service, clock)
	request := clock.next(test)
	if retry := retryStatus(test, service, "certificate"); retry["classification"] != "permanent" || retry["next_retry"] != nil {
		test.Fatalf("known material corruption retried: %+v", retry)
	}
	stop()
	leaf, issuer, key, err := material(policy.Domains)
	if err != nil {
		test.Fatal(err)
	}
	seedNative(test, directory, policy, append(leaf, issuer...), issuer, key)
	clock.mutex.Lock()
	clock.now = request.at.Add(time.Second)
	clock.mutex.Unlock()
	retryDaemon(test, manager.New(configuration, nil), clock)
	clock.next(test)
	if retry := retryStatus(test, service, "certificate"); retry["result"] != "success" {
		test.Fatalf("repaired material never recovered: %+v", retry)
	}
	if data, _ := os.ReadFile(trace); len(data) != 0 {
		test.Fatalf("material repair requested ACME: %q", data)
	}
}

func TestDaemonCorruptDeploymentStateIsPermanent(test *testing.T) {
	for _, content := range []string{`{"version":99,"records":{"future":true}}`, `{broken`} {
		test.Run(content, func(test *testing.T) {
			configuration, _ := deploymentFixture(test)
			configuration.Docker.WatchEvents = false
			configuration.Scheduler.RunOnStart = false
			path := filepath.Join(configuration.Storage.Path, "state", "example", "deployments.json")
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				test.Fatal(err)
			}
			service := manager.New(configuration, nil)
			clock := newClock()
			retryDaemon(test, service, clock)
			request := clock.next(test)
			if retry := retryStatus(test, service, "deployment"); retry["classification"] != "permanent" || retry["next_retry"] != nil ||
				request.at.Hour() != 0 {
				test.Fatalf("permanent deployment state repeatedly queued: %+v next %s", retry, request.at)
			}
			if data, _ := os.ReadFile(path); string(data) != content {
				test.Fatal("unknown deployment state was overwritten")
			}
		})
	}
}

func retryDaemon(test *testing.T, service *manager.Manager, clock *controlledClock) func() {
	test.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- service.Daemon(ctx, "example", clock) }()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					test.Errorf("daemon stopped: %v", err)
				}
			case <-time.After(20 * time.Second):
				test.Fatal("retry daemon did not stop")
			}
		})
	}
	test.Cleanup(stop)
	return stop
}

func TestDaemonDeploymentRetryPreservesStartupRenewalPolicy(test *testing.T) {
	for _, runOnStart := range []bool{false, true} {
		test.Run(map[bool]string{false: "disabled", true: "enabled"}[runOnStart], func(test *testing.T) {
			configuration, fixture := deploymentFixture(test)
			executable, err := os.Executable()
			if err != nil {
				test.Fatal(err)
			}
			configuration.Lego.Binary = executable
			configuration.Certificates[0].Env["FIXTURE_MODE"] = "renew-skip"
			trace := configuration.Certificates[0].Env["FIXTURE_TRACE"]
			configuration.Docker.WatchEvents = false
			configuration.Scheduler.RunOnStart = false
			configuration.Scheduler.Retry.Jitter = false
			configuration.Scheduler.Retry.InitialInterval = 10 * time.Second
			var down atomic.Bool
			down.Store(true)
			var attempts atomic.Int32
			fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
				if request.URL.Path == "/v1.52/containers/json" {
					attempts.Add(1)
					if down.Load() {
						http.Error(writer, "Docker unavailable", http.StatusServiceUnavailable)
						return true
					}
				}
				return false
			}
			service := manager.New(configuration, nil)
			clock := newClock()
			stop := retryDaemon(test, service, clock)
			request := clock.next(test)
			start := clock.Now()
			if !request.at.Equal(start.Add(10*time.Second)) || attempts.Load() != 2 {
				test.Fatalf("deployment was not queued independently: %s, attempts %d", request.at, attempts.Load())
			}
			before := retryStatus(test, service, "certificate")
			deploymentBefore := retryStatus(test, service, "deployment")
			stop()
			clock.mutex.Lock()
			clock.now = start.Add(3 * time.Second)
			clock.mutex.Unlock()
			configuration.Scheduler.RunOnStart = runOnStart
			service = manager.New(configuration, nil)
			stop = retryDaemon(test, service, clock)
			request = clock.next(test)
			expectedTrace := "x"
			if runOnStart {
				expectedTrace += "x"
			}
			if data, err := os.ReadFile(trace); err != nil || string(data) != expectedTrace {
				test.Fatalf("startup renewal policy was ignored: trace %q, expected %q, error %v", data, expectedTrace, err)
			}
			afterStartup := retryStatus(test, service, "certificate")
			deploymentStartup := retryStatus(test, service, "deployment")
			if attempts.Load() != 2 || !request.at.Equal(start.Add(10*time.Second)) ||
				deploymentStartup["next_retry"] != deploymentBefore["next_retry"] || deploymentStartup["attempts"] != float64(1) {
				test.Fatalf("restart bypassed deployment backoff: %s, attempts %d, retry %+v", request.at, attempts.Load(), deploymentStartup)
			}
			if runOnStart == (before["last_attempt"] == afterStartup["last_attempt"]) {
				test.Fatalf("startup certificate attempt did not follow run_on_start: before %+v after %+v", before, afterStartup)
			}
			down.Store(false)
			clock.advance(request, request.at)
			clock.next(test)
			after := retryStatus(test, service, "certificate")
			retry := retryStatus(test, service, "deployment")
			if afterStartup["last_attempt"] != after["last_attempt"] || after["result"] != "success" ||
				retry["result"] != "success" || retry["attempts"] != float64(2) || retry["next_retry"] != nil {
				test.Fatalf("deployment retry changed certificate outcome: before %+v after %+v deployment %+v", afterStartup, after, retry)
			}
			if data, err := os.ReadFile(trace); err != nil || string(data) != expectedTrace {
				test.Fatalf("deployment retry invoked certificate operation: trace %q, error %v", data, err)
			}
			if arguments, err := os.ReadFile(trace + ".args"); err != nil || strings.Contains(string(arguments), "--renew-force") {
				test.Fatalf("startup check forced renewal: arguments %q, error %v", arguments, err)
			}
			fixture.mutex.Lock()
			copies := len(fixture.copies["first"]) + len(fixture.copies["second"])
			fixture.mutex.Unlock()
			if copies == 0 {
				test.Fatal("Docker recovery did not deploy existing materials")
			}
			stop()
		})
	}
}

func TestDaemonRetryBackoffBoundariesAndAttemptLimit(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
	configuration.Scheduler.Retry = config.Retry{
		Enabled: true, InitialInterval: 10 * time.Second, MaxInterval: 25 * time.Second,
		Multiplier: 2, MaxAttempts: 3,
	}
	service := manager.New(configuration, nil)
	clock := newClock()
	startDaemon(test, service, clock, "example")
	start := clock.Now()
	request := clock.next(test)
	if !request.at.Equal(start.Add(10 * time.Second)) {
		test.Fatalf("first retry: got %s want %s", request.at, start.Add(10*time.Second))
	}
	clock.advance(request, start.Add(9*time.Second))
	request = clock.next(test)
	data, _ := os.ReadFile(trace)
	if string(data) != "x" || !request.at.Equal(start.Add(10*time.Second)) {
		test.Fatalf("early wake ran work: %q, next %s", data, request.at)
	}
	clock.advance(request, request.at)
	request = clock.next(test)
	if !request.at.Equal(start.Add(30 * time.Second)) {
		test.Fatalf("second retry: %s", request.at)
	}
	clock.advance(request, request.at)
	request = clock.next(test)
	if request.at.Format(time.RFC3339) != "2026-12-01T00:00:00Z" {
		test.Fatalf("exhausted retry stayed queued: %s", request.at)
	}
	data, _ = os.ReadFile(trace)
	retry := retryStatus(test, service, "certificate")
	if string(data) != "xxx" || retry["attempts"] != float64(3) ||
		retry["result"] != "failed" || retry["classification"] != "exhausted" || retry["next_retry"] != nil {
		test.Fatalf("attempt limit or status: %q, %+v", data, retry)
	}
}

func TestDaemonStartupPreservesCertificateBackoff(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	service := manager.New(configuration, nil)
	if err := service.Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
	configuration.Scheduler.RunOnStart = true
	configuration.Scheduler.Retry.Jitter = false
	configuration.Scheduler.Retry.InitialInterval = 10 * time.Second
	service = manager.New(configuration, nil)
	clock := newClock()
	stop := retryDaemon(test, service, clock)
	request := clock.next(test)
	before := retryStatus(test, service, "certificate")
	stop()
	clock.mutex.Lock()
	clock.now = clock.now.Add(3 * time.Second)
	clock.mutex.Unlock()
	service = manager.New(configuration, nil)
	retryDaemon(test, service, clock)
	restarted := clock.next(test)
	after := retryStatus(test, service, "certificate")
	if data, err := os.ReadFile(trace); err != nil || string(data) != "xx" ||
		!restarted.at.Equal(request.at) || before["last_attempt"] != after["last_attempt"] ||
		before["next_retry"] != after["next_retry"] || after["attempts"] != float64(1) {
		test.Fatalf("startup bypassed certificate backoff: before %+v after %+v trace %q error %v", before, after, data, err)
	}
	clock.advance(restarted, restarted.at)
	clock.next(test)
	if retry := retryStatus(test, service, "certificate"); retry["attempts"] != float64(2) {
		test.Fatalf("certificate retry did not resume when due: %+v", retry)
	}
}

func TestDaemonRetryStatusAndConfigurationIdentity(test *testing.T) {
	filename, directory, _ := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
	configuration.Scheduler.Retry.Jitter = false
	service := manager.New(configuration, nil)
	clock := newClock()
	stop := retryDaemon(test, service, clock)
	request := clock.next(test)
	stop()
	path := filepath.Join(directory, "state", "example", "scheduler.json")
	before, _ := os.ReadFile(path)
	filename = saveCLIConfig(test, configuration)
	for _, output := range []string{"json", "text"} {
		var stdout, stderr bytes.Buffer
		if code := cli.Execute(context.Background(), []string{"status", "--config", filename, "--output", output}, &stdout, &stderr); code != 0 {
			test.Fatalf("status failed: %d %s", code, stderr.String())
		}
		if output == "text" && !strings.Contains(stdout.String(), "certificate_retry: attempts=1 result=failed classification=transient") {
			test.Fatalf("text status hid retry evidence: %s", stdout.String())
		}
		if output == "json" && (!strings.Contains(stdout.String(), `"attempts":1`) || !strings.Contains(stdout.String(), `"next_retry"`)) {
			test.Fatalf("JSON status hid retry evidence: %s", stdout.String())
		}
	}
	statuses, err := service.Status(context.Background(), "example")
	if err != nil || statuses[0].Schedule.NextRetry == nil || !statuses[0].Schedule.NextRetry.Equal(request.at) {
		test.Fatalf("status changed the saved retry timestamp: %+v %v", statuses, err)
	}
	configuration.Scheduler.Retry.Enabled = false
	statuses, err = manager.New(configuration, nil).Status(context.Background(), "example")
	if err != nil || statuses[0].Schedule.NextRetry != nil {
		test.Fatalf("disabled retry shown as active: %+v %v", statuses, err)
	}
	configuration.Scheduler.Retry.Enabled = true
	configuration.Certificates[0].Env["CF_DNS_API_TOKEN"] = "rotated-secret"
	statuses, err = manager.New(configuration, nil).Status(context.Background(), "example")
	if err != nil || statuses[0].Schedule.NextRetry == nil || !statuses[0].Schedule.NextRetry.Equal(request.at) || statuses[0].Schedule.Last.CertificateRetry.Attempts != 1 {
		test.Fatalf("credential rotation changed non-sensitive retry identity: %+v %v", statuses, err)
	}
	configuration.Defaults.CAs[0].EAB = config.EAB{Enabled: true, KID: "rotated-eab-kid", HMAC: "cm90YXRlZC1lYWItc2VjcmV0"}
	rotated, err := config.Load(saveCLIConfig(test, configuration), config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	statuses, err = manager.New(rotated, nil).Status(context.Background(), "example")
	if err != nil || statuses[0].Schedule.NextRetry == nil || !statuses[0].Schedule.NextRetry.Equal(request.at) {
		test.Fatalf("EAB rotation changed non-sensitive retry identity: %+v %v", statuses, err)
	}
	for _, change := range []string{"name", "email", "directory"} {
		changed := changedCA(test, rotated, change)
		statuses, err = manager.New(changed, nil).Status(context.Background(), "example")
		if err != nil || statuses[0].Schedule.NextRetry != nil {
			test.Fatalf("CA %s change revived old retry: %+v %v", change, statuses, err)
		}
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) || bytes.Contains(after, []byte("fixture-secret")) || bytes.Contains(after, []byte("rotated-eab")) {
		test.Fatal("status mutated retry state or state exposed credentials")
	}
	if request.at.IsZero() {
		test.Fatal("fixture did not enqueue a retry")
	}
}

func TestDaemonManualDeploymentCoalescesSavedRetry(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Docker.WatchEvents = false
	configuration.Scheduler.RunOnStart = false
	configuration.Scheduler.Retry.Jitter = false
	var down atomic.Bool
	down.Store(true)
	var discoveries atomic.Int32
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.URL.Path == "/v1.52/containers/json" {
			discoveries.Add(1)
			if down.Load() {
				http.Error(writer, "unavailable", http.StatusServiceUnavailable)
				return true
			}
		}
		return false
	}
	service := manager.New(configuration, nil)
	clock := newClock()
	clock.now = time.Now().UTC().Add(-time.Minute)
	stop := retryDaemon(test, service, clock)
	request := clock.next(test)
	down.Store(false)
	if err := service.Deploy(context.Background(), "example", false); err != nil {
		test.Fatal(err)
	}
	before := discoveries.Load()
	clock.advance(request, request.at)
	next := clock.next(test)
	if discoveries.Load() != before || next.at.Hour() != 0 {
		test.Fatalf("manual success left duplicate deployment queued: calls %d -> %d next %s", before, discoveries.Load(), next.at)
	}
	if retry := retryStatus(test, service, "deployment"); retry["attempts"] != float64(2) || retry["result"] != "success" || retry["next_retry"] != nil {
		test.Fatalf("manual completion did not settle persisted retry: %+v", retry)
	}
	stop()
}

func TestDaemonCronAndRetryAtSameInstantRunOneAttempt(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
	configuration.Scheduler.Cron = "* * * * *"
	configuration.Scheduler.Retry = config.Retry{
		Enabled: true, InitialInterval: time.Minute, MaxInterval: time.Minute, Multiplier: 1,
	}
	service := manager.New(configuration, nil)
	clock := newClock()
	retryDaemon(test, service, clock)
	request := clock.next(test)
	clock.advance(request, request.at)
	clock.next(test)
	data, _ := os.ReadFile(trace)
	if retry := retryStatus(test, service, "certificate"); string(data) != "xx" || retry["attempts"] != float64(2) {
		test.Fatalf("Cron and retry duplicated work: %q %+v", data, retry)
	}
}

func TestDaemonInterruptedAttemptRecoversWithoutRepeatingACME(test *testing.T) {
	for _, existing := range []bool{false, true} {
		test.Run(map[bool]string{false: "unknown_missing", true: "unknown_native"}[existing], func(test *testing.T) {
			filename, directory, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			service := manager.New(configuration, nil)
			if existing {
				if err := service.Issue(context.Background(), "example"); err != nil {
					test.Fatal(err)
				}
			}
			configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
			configuration.Scheduler.Retry.Jitter = false
			service = manager.New(configuration, nil)
			clock := newClock()
			stop := retryDaemon(test, service, clock)
			request := clock.next(test)
			stop()
			path := filepath.Join(directory, "state", "example", "scheduler.json")
			var state manager.SchedulerState
			if err := storage.ReadJSON(path, &state); err != nil {
				test.Fatal(err)
			}
			state.Certificate, state.CertificateRetry.Result = "unknown", "unknown"
			state.CertificateRetry.Classification, state.CertificateRetry.FinishedAt = "interrupted", nil
			if err := storage.WriteJSON(path, state); err != nil {
				test.Fatal(err)
			}
			before, _ := os.ReadFile(trace)
			clock.mutex.Lock()
			clock.now = request.at.Add(time.Second)
			clock.mutex.Unlock()
			stop = retryDaemon(test, manager.New(configuration, nil), clock)
			clock.next(test)
			after, _ := os.ReadFile(trace)
			retry := retryStatus(test, service, "certificate")
			if !bytes.Equal(before, after) || existing && retry["result"] != "success" ||
				!existing && (retry["classification"] != "permanent" || retry["next_retry"] != nil) {
				test.Fatalf("unknown outcome repeated issuance or claimed unavailable material: before %q after %q retry %+v", before, after, retry)
			}
			stop()
		})
	}
}

func TestDaemonExhaustedRetryRemainsExhaustedAfterRestart(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
	configuration.Scheduler.Retry.MaxAttempts = 1
	service := manager.New(configuration, nil)
	clock := newClock()
	stop := retryDaemon(test, service, clock)
	clock.next(test)
	stop()
	clock.mutex.Lock()
	clock.now = clock.now.Add(time.Minute)
	clock.mutex.Unlock()
	retryDaemon(test, manager.New(configuration, nil), clock)
	clock.next(test)
	if data, _ := os.ReadFile(trace); string(data) != "x" {
		test.Fatalf("restart bypassed saved attempt limit: %q", data)
	}
	if retry := retryStatus(test, service, "certificate"); retry["classification"] != "exhausted" || retry["attempts"] != float64(1) {
		test.Fatalf("exhaustion was not preserved: %+v", retry)
	}
}

func TestDaemonDockerFailureKeepsOtherCertificateIndependent(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Docker.WatchEvents = false
	configuration.Scheduler.RunOnStart = false
	executable, _ := os.Executable()
	configuration.Lego.Binary = executable
	other := configuration.Certificates[0]
	other.Name, other.Deploy, other.Env = "healthy", nil, maps.Clone(other.Env)
	trace := filepath.Join(test.TempDir(), "healthy-trace")
	other.Env["FIXTURE_TRACE"] = trace
	configuration.Certificates = append(configuration.Certificates, other)
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.URL.Path == "/v1.52/containers/json" {
			http.Error(writer, "unavailable", http.StatusServiceUnavailable)
			return true
		}
		return false
	}
	service := manager.New(configuration, nil)
	clock := newClock()
	startDaemon(test, service, clock, "")
	clock.next(test)
	clock.next(test)
	if data, _ := os.ReadFile(trace); string(data) != "x" {
		test.Fatalf("Docker failure prevented unrelated issuance: %q", data)
	}
	if _, err := service.Snapshot(context.Background(), "healthy"); err != nil {
		test.Fatal(err)
	}
	if retry := retryStatus(test, service, "deployment"); retry["result"] != "failed" || retry["next_retry"] == nil {
		test.Fatalf("Docker outage did not remain independently queued: %+v", retry)
	}
}

func TestDaemonCancellationDuringRetryRetainsProcessLockOwnership(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Docker.WatchEvents = false
	configuration.Scheduler.RunOnStart = false
	configuration.Scheduler.Retry.Jitter = false
	var block atomic.Bool
	started := make(chan struct{})
	var start sync.Once
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.URL.Path == "/v1.52/containers/json" {
			if block.Load() {
				start.Do(func() { close(started) })
				<-request.Context().Done()
			} else {
				http.Error(writer, "unavailable", http.StatusServiceUnavailable)
			}
			return true
		}
		return false
	}
	service := manager.New(configuration, nil)
	clock := newClock()
	stop := retryDaemon(test, service, clock)
	request := clock.next(test)
	block.Store(true)
	clock.advance(request, request.at)
	select {
	case <-started:
	case <-time.After(20 * time.Second):
		test.Fatal("retry did not enter Docker SDK")
	}
	executable, _ := os.Executable()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, executable, "issue", "--config", saveCLIConfig(test, configuration), "--name", "example", "--no-deploy")
	ready := filepath.Join(test.TempDir(), "ready")
	child.Env = append(os.Environ(), "FIXTURE_PROCESS=cli", "FIXTURE_CLI_READY="+ready)
	var output bytes.Buffer
	child.Stdout, child.Stderr = &output, &output
	if err := child.Start(); err != nil {
		test.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- child.Wait() }()
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			test.Fatal("manual CLI did not start")
		case <-time.After(10 * time.Millisecond):
		}
	}
	select {
	case err := <-done:
		test.Fatalf("manual process bypassed active retry lock: %v %s", err, output.String())
	case <-time.After(150 * time.Millisecond):
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			test.Fatalf("manual process could not reuse retry lock: %v %s", err, output.String())
		}
	case <-ctx.Done():
		test.Fatal("retry failed to release process lock")
	}
	if _, err := service.Snapshot(ctx, "example"); err != nil {
		test.Fatalf("retry did not release global slot: %v", err)
	}
}

func TestDaemonDeploymentHintsRespectSavedRetryPolicy(test *testing.T) {
	for _, limit := range []int{0, 1} {
		test.Run(map[int]string{0: "backoff", 1: "exhausted"}[limit], func(test *testing.T) {
			configuration, fixture := deploymentFixture(test)
			configuration.Scheduler.RunOnStart = false
			configuration.Scheduler.Retry.InitialInterval = time.Hour
			configuration.Scheduler.Retry.MaxInterval = time.Hour
			configuration.Scheduler.Retry.MaxAttempts = limit
			configuration.Scheduler.Retry.Jitter = false
			configuration.Docker.ReconnectInterval = 30 * time.Millisecond
			configuration.Docker.ReconcileInterval = 30 * time.Millisecond
			var discoveries, connections atomic.Int32
			fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
				if strings.HasSuffix(request.URL.Path, "/events") {
					connections.Add(1)
					http.Error(writer, "unavailable", http.StatusServiceUnavailable)
					return true
				}
				if request.URL.Path == "/v1.52/containers/json" {
					discoveries.Add(1)
					http.Error(writer, "unavailable", http.StatusServiceUnavailable)
					return true
				}
				return false
			}
			service := manager.New(configuration, nil)
			clock := newClock()
			clock.now = time.Now().UTC().Add(-time.Minute)
			stop := retryDaemon(test, service, clock)
			clock.next(test)
			eventually(test, func() bool { return connections.Load() >= 3 })
			timer := time.NewTimer(100 * time.Millisecond)
			<-timer.C
			stop()
			retry := retryStatus(test, service, "deployment")
			if discoveries.Load() != 2 || retry["attempts"] != float64(1) {
				test.Fatalf("deployment hints bypassed saved retry policy: discoveries=%d retry=%+v", discoveries.Load(), retry)
			}
		})
	}
}

func TestDaemonCertificateRetryDeploysRecoveredNewMaterial(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Scheduler.RunOnStart = false
	configuration.Scheduler.Retry.Jitter = false
	configuration.Docker.WatchEvents = false
	executable, _ := os.Executable()
	configuration.Lego.Binary = executable
	filename := saveCLIConfig(test, configuration)
	reloadFixtureServer(test, filename, configuration, configuration.Certificates[0].Server+"/changed")
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
	policy := configuration.Certificates[0]
	service := manager.New(configuration, nil)
	clock := newClock()
	stop := retryDaemon(test, service, clock)
	request := clock.next(test)
	before, _ := os.ReadFile(policy.Env["FIXTURE_TRACE"])
	leaf, issuer, key, err := material(policy.Domains)
	if err != nil {
		test.Fatal(err)
	}
	seedNative(test, configuration.Storage.Path, policy, append(leaf, issuer...), issuer, key)
	clock.advance(request, request.at)
	clock.next(test)
	stop()
	after, _ := os.ReadFile(policy.Env["FIXTURE_TRACE"])
	fixture.mutex.Lock()
	copies := len(fixture.copies["first"]) + len(fixture.copies["second"])
	fixture.mutex.Unlock()
	if !bytes.Equal(before, after) || copies == 0 {
		test.Fatalf("recovered material was not deployed without more ACME: before=%q after=%q copies=%d", before, after, copies)
	}
	if retry := retryStatus(test, service, "deployment"); retry["result"] != "success" || retry["next_retry"] != nil {
		test.Fatalf("new material did not settle deployment: %+v", retry)
	}
}
