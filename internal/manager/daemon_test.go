package manager_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"go.yaml.in/yaml/v3"

	"github.com/tuxsu/lego-docker/internal/cli"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/manager"
)

type clockWait struct {
	at   time.Time
	wake chan struct{}
}

type controlledClock struct {
	mutex sync.Mutex
	now   time.Time
	waits chan clockWait
}

func newClock() *controlledClock {
	return &controlledClock{now: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC), waits: make(chan clockWait, 10)}
}

func (clock *controlledClock) Now() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	return clock.now
}

func (clock *controlledClock) WaitUntil(ctx context.Context, at time.Time) error {
	request := clockWait{at: at, wake: make(chan struct{})}
	select {
	case clock.waits <- request:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-request.wake:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (clock *controlledClock) next(test *testing.T) clockWait {
	test.Helper()
	select {
	case request := <-clock.waits:
		return request
	case <-time.After(20 * time.Second):
		test.Fatal("daemon did not reach the next schedule")
		return clockWait{}
	}
}

func (clock *controlledClock) advance(request clockWait, at time.Time) {
	clock.mutex.Lock()
	clock.now = at
	clock.mutex.Unlock()
	close(request.wake)
}

func startDaemon(test *testing.T, service *manager.Manager, clock *controlledClock, name string) context.CancelFunc {
	test.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- service.Daemon(ctx, name, clock) }()
	test.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				test.Errorf("daemon shutdown: %v", err)
			}
		case <-time.After(20 * time.Second):
			test.Error("daemon did not wait for its tasks to stop")
		}
	})
	return cancel
}

func TestDaemonStartupAndScheduledChecksReuseMaterialsWithoutCatchup(test *testing.T) {
	for _, runOnStart := range []bool{false, true} {
		test.Run(map[bool]string{false: "reuse", true: "check"}[runOnStart], func(test *testing.T) {
			filename, _, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			configuration.Scheduler.RunOnStart = runOnStart
			service := manager.New(configuration, nil)
			clock := newClock()
			cancel := startDaemon(test, service, clock, "example")
			clock.next(test)
			data, _ := os.ReadFile(trace)
			if string(data) != "x" {
				test.Fatalf("missing startup certificate not issued once: %q", data)
			}
			cancel()
		})
	}
}

func TestDaemonExistingStartupPolicyAndNoCatchup(test *testing.T) {
	for _, runOnStart := range []bool{false, true} {
		test.Run(map[bool]string{false: "reuse", true: "check"}[runOnStart], func(test *testing.T) {
			filename, directory, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			configuration.Scheduler.RunOnStart = runOnStart
			service := manager.New(configuration, nil)
			if err := service.Issue(context.Background(), "example"); err != nil {
				test.Fatal(err)
			}
			configuration.Certificates[0].Env["FIXTURE_MODE"] = "renew-skip"
			clock := newClock()
			startDaemon(test, service, clock, "")
			request := clock.next(test)
			want := "x"
			if runOnStart {
				want = "xx"
			}
			data, _ := os.ReadFile(trace)
			if string(data) != want {
				test.Fatalf("startup policy: got %q want %q", data, want)
			}
			clock.advance(request, time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
			request = clock.next(test)
			if request.at.Format(time.RFC3339) != "2026-12-06T00:00:00Z" {
				test.Fatalf("missed ticks were queued: %s", request.at)
			}
			data, _ = os.ReadFile(trace)
			if string(data) != want+"x" {
				test.Fatalf("scheduled check caught up or did not run: %q", data)
			}
			arguments, _ := os.ReadFile(trace + ".args")
			if strings.Contains(string(arguments), "--renew-force") || strings.Contains(string(arguments), "--renew-days") {
				test.Fatalf("ordinary check altered official renewal defaults: %s", arguments)
			}
			state, err := os.ReadFile(filepath.Join(directory, "state", "example", "scheduler.json"))
			var actual manager.SchedulerState
			if err != nil || json.Unmarshal(state, &actual) != nil || actual.SchemaVersion != 1 || actual.Certificate != "success" {
				test.Fatalf("missing scheduler result: %s %v", state, err)
			}
		})
	}
}

func TestStatusReportsPlanAndKnownDeploymentsWithoutMutatingState(test *testing.T) {
	configuration, _ := deploymentFixture(test)
	service := manager.New(configuration, nil)
	if err := service.Deploy(context.Background(), "example", false); err != nil {
		test.Fatal(err)
	}
	path := filepath.Join(configuration.Storage.Path, "state", "example", "deployments.json")
	before, _ := os.ReadFile(path)
	statuses, err := service.Status(context.Background(), "example")
	if err != nil || len(statuses) != 1 {
		test.Fatalf("status: %+v %v", statuses, err)
	}
	actual := statuses[0]
	if actual.Deployment.State != "success" || len(actual.Deployment.Records) != 4 ||
		actual.Schedule.State != "scheduled" || actual.Schedule.NextCheck == nil ||
		!actual.Schedule.NextCheck.After(time.Now()) || actual.Schedule.Timezone != "UTC" {
		test.Fatalf("status lacks actual plan/deployment evidence: %+v", actual)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		test.Fatal("status rewrote deployment state")
	}
	if _, err := os.Stat(filepath.Join(configuration.Storage.Path, "state", "example", "scheduler.json")); !os.IsNotExist(err) {
		test.Fatalf("status created scheduler state: %v", err)
	}
}

func TestPlanUsesEffectiveFiveFieldCronAndTimezone(test *testing.T) {
	filename, _, _ := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Timezone = "Asia/Shanghai"
	configuration.Certificates[0].Cron = "30 9 * * 1"
	service := manager.New(configuration, nil)
	plans, err := service.Plan("example", time.Date(2026, 11, 30, 1, 30, 0, 0, time.UTC))
	if err != nil || len(plans) != 1 {
		test.Fatalf("plan: %+v %v", plans, err)
	}
	if plans[0].NextCheck.Format(time.RFC3339) != "2026-12-07T09:30:00+08:00" {
		test.Fatalf("next Monday strictly after current tick: %+v", plans[0])
	}
	configuration.Certificates[0].Cron = ""
	service = manager.New(configuration, nil)
	plans, err = service.Plan("", time.Date(2026, 11, 30, 1, 30, 0, 0, time.UTC))
	if err != nil || plans[0].NextCheck.Format(time.RFC3339) != "2026-12-01T00:00:00+08:00" {
		test.Fatalf("daily default: %+v %v", plans, err)
	}
	for _, expression := range []string{"* * * * * *", "@daily", "CRON_TZ=UTC 0 0 * * *"} {
		configuration.Certificates[0].Cron = expression
		service = manager.New(configuration, nil)
		if _, err := service.Plan("", time.Now()); err == nil {
			test.Fatalf("accepted non-five-field expression %q", expression)
		}
	}
	configuration.Certificates[0].Cron = "0 0 * * *"
	service = manager.New(configuration, nil)
	if _, err := service.Plan("missing", time.Now()); err == nil {
		test.Fatal("unknown selection accepted")
	}
	configuration.Timezone = "not/a/timezone"
	service = manager.New(configuration, nil)
	if _, err := service.Plan("", time.Now()); err == nil {
		test.Fatal("invalid timezone accepted")
	}
}

func TestDaemonKeepsCertificateAndDeploymentResultsIndependent(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Scheduler.RunOnStart = false
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.Method == http.MethodPut {
			http.Error(writer, "temporary copy failure", http.StatusInternalServerError)
			return true
		}
		return false
	}
	service := manager.New(configuration, nil)
	clock := newClock()
	startDaemon(test, service, clock, "example")
	request := clock.next(test)
	path := filepath.Join(configuration.Storage.Path, "state", "example", "scheduler.json")
	data, _ := os.ReadFile(path)
	var state manager.SchedulerState
	if json.Unmarshal(data, &state) != nil || state.Certificate != "success" || state.Deployment != "failed" {
		test.Fatalf("deployment failure changed certificate result: %s", data)
	}
	clock.advance(request, request.at)
	clock.next(test)
}

func TestDaemonRefusesFutureOrCorruptSchedulerStateBeforeIssuance(test *testing.T) {
	for _, content := range []string{`{"schema_version":2,"last_check":{"future":true}}`, `{"schema_version":1,`} {
		test.Run(content, func(test *testing.T) {
			filename, directory, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			path := filepath.Join(directory, "state", "example", "scheduler.json")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				test.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				test.Fatal(err)
			}
			if err := manager.New(configuration, nil).Daemon(context.Background(), "", newClock()); err == nil {
				test.Fatal("unreadable scheduler state was overwritten")
			}
			statuses, err := manager.New(configuration, nil).Status(context.Background(), "example")
			if err == nil || len(statuses) != 1 || statuses[0].Schedule.State != "invalid" {
				test.Fatalf("status concealed invalid scheduler state: %+v %v", statuses, err)
			}
			data, _ := os.ReadFile(path)
			if string(data) != content {
				test.Fatal("scheduler state was changed")
			}
			if _, err := os.Stat(trace); !os.IsNotExist(err) {
				test.Fatal("daemon issued before validating scheduler state")
			}
		})
	}
}

func TestDaemonCanceledContextStartsNoTasks(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := manager.New(configuration, nil).Daemon(ctx, "example", newClock()); err != nil {
		test.Fatalf("shutdown before intake was not graceful: %v", err)
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		test.Fatal("daemon admitted a task after cancellation")
	}
}

func TestDaemonCancellationStopsChildrenAndBlocksManualCommandsAcrossProcesses(test *testing.T) {
	filename, directory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	heartbeat := filepath.Join(test.TempDir(), "heartbeat")
	test.Setenv("FIXTURE_HEARTBEAT", heartbeat)
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "wait"
	service := manager.New(configuration, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- service.Daemon(ctx, "example", newClock()) }()
	deadline := time.After(20 * time.Second)
	for {
		if _, err := os.Stat(heartbeat); err == nil {
			break
		}
		select {
		case <-deadline:
			test.Fatal("daemon child did not start")
		case <-time.After(10 * time.Millisecond):
		}
	}
	executable, _ := os.Executable()
	commandContext, stopCommand := context.WithTimeout(context.Background(), 20*time.Second)
	defer stopCommand()
	child := exec.CommandContext(commandContext, executable, "issue", "--config", filename, "--name", "example", "--no-deploy")
	ready := filepath.Join(test.TempDir(), "ready")
	child.Env = append(os.Environ(), "FIXTURE_PROCESS=cli", "FIXTURE_CLI_READY="+ready)
	var output bytes.Buffer
	child.Stdout, child.Stderr = &output, &output
	if err := child.Start(); err != nil {
		test.Fatal(err)
	}
	childDone := make(chan error, 1)
	go func() { childDone <- child.Wait() }()
	deadline = time.After(15 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case <-deadline:
			test.Fatal("manual CLI process did not start")
		case <-time.After(10 * time.Millisecond):
		}
	}
	select {
	case err := <-childDone:
		test.Fatalf("manual command did not wait for daemon certificate lock: %v %s", err, output.String())
	case <-time.After(150 * time.Millisecond):
	}
	data, _ := os.ReadFile(trace)
	if string(data) != "x" {
		test.Fatalf("manual process started overlapping ACME: %q", data)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			test.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		test.Fatal("daemon did not stop children and join workers")
	}
	before, _ := os.ReadFile(heartbeat)
	time.Sleep(150 * time.Millisecond)
	after, _ := os.ReadFile(heartbeat)
	if !bytes.Equal(before, after) {
		test.Fatal("daemon returned while descendant was alive")
	}
	select {
	case err := <-childDone:
		if err != nil {
			test.Fatalf("manual process did not resume after daemon released lock: %v %s", err, output.String())
		}
	case <-time.After(15 * time.Second):
		test.Fatal("manual process remained blocked after daemon shutdown")
	}
	delete(configuration.Certificates[0].Env, "FIXTURE_MODE")
	if err := service.Issue(context.Background(), "example"); err != nil {
		test.Fatalf("daemon did not release slot and certificate lock: %v", err)
	}
	if _, err := os.Stat(filepath.Join(directory, "locks", "example.lock")); err != nil {
		test.Fatal("daemon removed persistent lock file")
	}
}

func TestDaemonTimeoutDoesNotExitAndReleasesGlobalSlot(test *testing.T) {
	filename, _, _ := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Scheduler.Concurrency = 1
	configuration.Scheduler.Timeout = 3 * time.Second
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "wait"
	test.Setenv("FIXTURE_HEARTBEAT", filepath.Join(test.TempDir(), "heartbeat"))
	healthy := configuration.Certificates[0]
	healthy.Name, healthy.Env = "healthy", maps.Clone(healthy.Env)
	delete(healthy.Env, "FIXTURE_MODE")
	configuration.Certificates = append(configuration.Certificates, healthy)
	service := manager.New(configuration, nil)
	clock := newClock()
	startDaemon(test, service, clock, "example")
	clock.next(test)
	if err := service.Issue(context.Background(), "healthy"); err != nil {
		test.Fatalf("timed out task held its global slot: %v", err)
	}
	if _, err := service.Snapshot(context.Background(), "healthy"); err != nil {
		test.Fatalf("timed out task prevented healthy certificate: %v", err)
	}
}

func TestDaemonGlobalSlotPrecedesCertificateAndContainerLocks(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	secondDeploymentCertificate(test, configuration)
	configuration.Scheduler.Concurrency = 1
	configuration.Scheduler.RunOnStart = false
	started, proceed := make(chan struct{}), make(chan struct{})
	var block, release sync.Once
	defer release.Do(func() { close(proceed) })
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.Method == http.MethodPut {
			block.Do(func() { close(started); <-proceed })
		}
		return false
	}
	service := manager.New(configuration, nil)
	clock := newClock()
	startDaemon(test, service, clock, "")
	select {
	case <-started:
	case <-time.After(20 * time.Second):
		test.Fatal("daemon did not enter deployment")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := service.Snapshot(ctx, "example"); !errors.Is(err, context.DeadlineExceeded) {
		test.Fatalf("snapshot bypassed global daemon concurrency limit: %v", err)
	}
	release.Do(func() { close(proceed) })
	clock.next(test)
	clock.next(test)
}

type panicOnceCore struct {
	zapcore.Core
	panicked atomic.Bool
}

func (core *panicOnceCore) Enabled(zapcore.Level) bool { return true }

func (core *panicOnceCore) With([]zapcore.Field) zapcore.Core { return core }

func (core *panicOnceCore) Check(entry zapcore.Entry, checked *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	return checked.AddCore(entry, core)
}

func (core *panicOnceCore) Write(entry zapcore.Entry, _ []zapcore.Field) error {
	if entry.Message == "certificate available" && core.panicked.CompareAndSwap(false, true) {
		panic("fixture-secret")
	}
	return nil
}

func TestDaemonPanicReleasesLocksAndRunsNextCheck(test *testing.T) {
	filename, directory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "renew-skip"
	configuration.Scheduler.RunOnStart = false
	core := &panicOnceCore{Core: zapcore.NewNopCore()}
	captured, observed := observer.New(zap.DebugLevel)
	service := manager.New(configuration, zap.New(zapcore.NewTee(core, captured)))
	clock := newClock()
	startDaemon(test, service, clock, "example")
	request := clock.next(test)
	if !core.panicked.Load() {
		test.Fatal("fixture did not exercise panic recovery")
	}
	panics := observed.FilterMessage("task panicked").All()
	if len(panics) != 1 || panics[0].ContextMap()["task_id"] == nil ||
		panics[0].ContextMap()["operation"] != "daemon" || panics[0].ContextMap()["certificate"] != "example" {
		test.Fatalf("panic recovery lost task context: %v", panics)
	}
	statuses, err := service.Status(context.Background(), "example")
	if err != nil || statuses[0].Schedule.Last.Certificate != "failed" || statuses[0].Schedule.Last.Deployment != "unknown" {
		test.Fatalf("panic incorrectly claimed a successful phase: %+v %v", statuses, err)
	}
	clock.advance(request, request.at)
	request = clock.next(test)
	data, _ := os.ReadFile(trace)
	if string(data) != "x" {
		test.Fatalf("panic recovery repeated certificate work: %q", data)
	}
	clock.advance(request, request.at)
	clock.next(test)
	data, _ = os.ReadFile(trace)
	if string(data) != "xx" {
		test.Fatalf("panic poisoned certificate lock or scheduling: %q", data)
	}
	state, _ := os.ReadFile(filepath.Join(directory, "state", "example", "scheduler.json"))
	if bytes.Contains(state, []byte("fixture-secret")) {
		test.Fatal("scheduler persisted raw panic")
	}
}

func TestProductionManagerLifecycle(test *testing.T) {
	executable := filepath.Join(test.TempDir(), "manager")
	if runtime.GOOS == "windows" {
		executable += ".exe"
	}
	build := exec.Command("go", "build", "-o", executable, "./cmd/manager")
	build.Dir = filepath.Join("..", "..")
	if output, err := build.CombinedOutput(); err != nil {
		test.Fatalf("build production main: %v %s", err, output)
	}
	test.Run("permanent configuration", func(test *testing.T) {
		command := exec.Command(executable, "daemon", "--config", filepath.Join(test.TempDir(), "missing"))
		output, err := command.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 78 {
			test.Fatalf("production configuration exit: %v %s", err, output)
		}
	})
	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		test.Run(signal.String(), func(test *testing.T) {
			if runtime.GOOS != "linux" {
				test.Skip("real main signal and Linux flock acceptance requires Linux")
			}
			filename, _, _ := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			heartbeat := filepath.Join(test.TempDir(), "heartbeat")
			test.Setenv("FIXTURE_HEARTBEAT", heartbeat)
			configuration.Certificates[0].Env["FIXTURE_MODE"] = "wait"
			data, _ := yaml.Marshal(configuration)
			if err := os.WriteFile(filename, data, 0600); err != nil {
				test.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, executable, "daemon", "--config", filename, "--no-deploy")
			var output bytes.Buffer
			command.Stdout, command.Stderr = &output, &output
			if err := command.Start(); err != nil {
				test.Fatal(err)
			}
			defer func() { _ = command.Process.Kill() }()
			deadline := time.After(20 * time.Second)
			for {
				if _, err := os.Stat(heartbeat); err == nil {
					break
				}
				select {
				case <-deadline:
					test.Fatal("production main did not start descendant")
				case <-time.After(10 * time.Millisecond):
				}
			}
			if err := command.Process.Signal(signal); err != nil {
				test.Fatal(err)
			}
			if err := command.Wait(); err != nil || !strings.Contains(output.String(), "daemon stopped") {
				test.Fatalf("production signal cleanup: %v %s", err, output.String())
			}
			before, _ := os.ReadFile(heartbeat)
			time.Sleep(150 * time.Millisecond)
			after, _ := os.ReadFile(heartbeat)
			if !bytes.Equal(before, after) {
				test.Fatal("main exited before descendant cleanup")
			}
			delete(configuration.Certificates[0].Env, "FIXTURE_MODE")
			if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
				test.Fatalf("signal retained certificate lock: %v", err)
			}
		})
	}
}

func TestCLIDaemonNoDeployAndCancellation(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Docker.Enabled = true
	test.Setenv("DOCKER_HOST", "invalid://must-not-initialize")
	data, _ := yaml.Marshal(configuration)
	if err := os.WriteFile(filename, data, 0600); err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- cli.Execute(ctx, []string{"daemon", "--config", filename, "--name", "example", "--no-deploy"}, &stdout, &stderr)
	}()
	deadline := time.After(20 * time.Second)
	for {
		if _, err := os.Stat(trace); err == nil {
			break
		}
		select {
		case <-deadline:
			test.Fatal("CLI daemon did not issue")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 || strings.Contains(stderr.String(), "Docker") {
			test.Fatalf("daemon cancellation/no-deploy: exit=%d %s", code, stderr.String())
		}
	case <-time.After(20 * time.Second):
		test.Fatal("CLI daemon did not stop")
	}
}
