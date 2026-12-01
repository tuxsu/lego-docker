package manager_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/cli"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/logging"
	"github.com/tuxsu/lego-docker/internal/manager"
	"github.com/tuxsu/lego-docker/internal/storage"
)

func changedCA(test *testing.T, configuration *config.Config, change string) *config.Config {
	test.Helper()
	alternate := configuration.Defaults.CAs[0]
	switch change {
	case "name":
		alternate.Name = "alternate"
	case "email":
		alternate.Email = "alternate@example.com"
	case "directory":
		alternate.Server += "/alternate"
	case "default":
		alternate.Name, alternate.Email = "alternate", "alternate@example.com"
		configuration.Defaults.CAs = append([]config.CAProfile{alternate}, configuration.Defaults.CAs...)
	}
	if change != "default" {
		configuration.Defaults.CAs[0] = alternate
	}
	for index := range configuration.Certificates {
		configuration.Certificates[index].CA = ""
	}
	updated, err := config.Load(saveCLIConfig(test, configuration), config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	return updated
}

func publishedFiles(test *testing.T, root string) map[string][]byte {
	test.Helper()
	files := make(map[string][]byte)
	for _, relative := range []string{
		"certificates/example/cert.pem", "certificates/example/chain.pem",
		"certificates/example/fullchain.pem", "certificates/example/privkey.pem",
		"certificates/example/combined.pem", "state/example/certificate.json", "state/example/recovery.pem",
	} {
		data, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			test.Fatal(err)
		}
		files[relative] = data
	}
	return files
}

func TestCAStatusAndDeploymentRefusal(test *testing.T) {
	for _, scenario := range []string{"name", "email", "directory", "default", "unknown", "missing"} {
		test.Run(scenario, func(test *testing.T) {
			configuration, _ := deploymentFixture(test)
			root := configuration.Storage.Path
			expected := "mismatch"
			switch scenario {
			case "unknown":
				expected = "unknown"
				if err := os.RemoveAll(filepath.Join(lego.NativePath(root, configuration.Certificates[0]), "certificates")); err != nil {
					test.Fatal(err)
				}
				path := filepath.Join(root, "state", "example", "certificate.json")
				var metadata certificate.Metadata
				if err := storage.ReadJSON(path, &metadata); err != nil {
					test.Fatal(err)
				}
				metadata.SchemaVersion, metadata.CA = 1, certificate.CAIdentity{}
				if err := storage.WriteJSON(path, metadata); err != nil {
					test.Fatal(err)
				}
			case "missing":
				expected = "missing"
				configuration.Certificates[0].Name = "missing"
			default:
				configuration = changedCA(test, configuration, scenario)
			}
			before := publishedFiles(test, root)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				calls.Add(1)
				http.Error(writer, "must not reach Docker", http.StatusInternalServerError)
			}))
			defer server.Close()
			configuration.Docker.Host = strings.Replace(server.URL, "http://", "tcp://", 1)
			filename := saveCLIConfig(test, configuration)
			for _, output := range []string{"json", "text"} {
				var stdout, stderr bytes.Buffer
				if code := cli.Execute(context.Background(), []string{"status", "--config", filename, "--output", output}, &stdout, &stderr); code != 0 {
					test.Fatalf("status failed: %d %s", code, stderr.String())
				}
				if output == "json" {
					var statuses []map[string]any
					if err := json.Unmarshal(stdout.Bytes(), &statuses); err != nil {
						test.Fatal(err)
					}
					status := statuses[0]
					deployment := status["deployment"].(map[string]any)
					selected, _ := status["selected_ca"].(map[string]any)
					if status["ca_match"] != expected || selected["name"] != configuration.Certificates[0].AccountIdentity().Name() ||
						status["matches_configuration"] != false || deployment["state"] != "paused" || deployment["paused_reason"] == "" {
						test.Fatalf("status hid CA refusal: %s", stdout.String())
					}
					if scenario == "unknown" || scenario == "missing" {
						if status["recorded_ca"] != nil {
							test.Fatalf("status guessed unknown provenance: %s", stdout.String())
						}
					} else if status["recorded_ca"].(map[string]any)["name"] != "primary" {
						test.Fatalf("status lost recorded identity: %s", stdout.String())
					}
				} else if !strings.Contains(stdout.String(), "selected_ca:") || !strings.Contains(stdout.String(), "recorded_ca:") ||
					!strings.Contains(stdout.String(), "ca_match: "+expected) || !strings.Contains(stdout.String(), "paused_reason:") {
					test.Fatalf("text status hid CA refusal: %s", stdout.String())
				}
			}
			service := manager.New(configuration, nil)
			for _, force := range []bool{false, true} {
				err := service.Deploy(context.Background(), "", force)
				if err == nil || !errors.Is(err, certificate.ErrPolicy) {
					test.Fatalf("deployment must explain refusal with policy cause, force=%t: %v", force, err)
				}
			}
			if calls.Load() != 0 || !reflect.DeepEqual(before, publishedFiles(test, root)) {
				test.Fatal("refused deployment contacted Docker or changed existing materials")
			}
			configuration.Docker.Host = "invalid://must-not-initialize"
			if err := manager.New(configuration, nil).Deploy(context.Background(), "", true); !errors.Is(err, certificate.ErrPolicy) {
				test.Fatalf("Docker initialized before checking materials: %v", err)
			}
		})
	}
}

func TestCASwitchIssuesWithoutWaitingForRenewal(test *testing.T) {
	for _, operation := range []string{"issue", "once"} {
		for _, change := range []string{"name", "email", "directory", "default"} {
			test.Run(operation+"/"+change, func(test *testing.T) {
				filename, root, trace := fixtureConfig(test)
				configuration, err := config.Load(filename, config.Overrides{})
				if err != nil {
					test.Fatal(err)
				}
				if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
					test.Fatal(err)
				}
				before := publishedFiles(test, root)
				configuration = changedCA(test, configuration, change)
				var stdout, stderr bytes.Buffer
				if code := cli.Execute(context.Background(), []string{operation, "--no-deploy", "--config", saveCLIConfig(test, configuration)}, &stdout, &stderr); code != 0 {
					test.Fatalf("switch failed: %d %s", code, stderr.String())
				}
				if calls, _ := os.ReadFile(trace); string(calls) != "xx" {
					test.Fatalf("switch did not issue promptly: %q", calls)
				}
				snapshot, err := manager.New(configuration, nil).Snapshot(context.Background(), "example")
				if err != nil || !snapshot.Metadata.MatchesCA(configuration.Certificates[0]) ||
					bytes.Equal(before["certificates/example/cert.pem"], snapshot.Files["cert.pem"]) {
					test.Fatalf("switch did not publish selected identity: %v", err)
				}
			})
		}
	}
}

func TestCASwitchFailurePreservesOutputsAndRenewDoesNotInitialize(test *testing.T) {
	for _, mode := range []string{"fail-before", "fail-after", "hook-fail"} {
		test.Run(mode, func(test *testing.T) {
			filename, root, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
				test.Fatal(err)
			}
			before := publishedFiles(test, root)
			configuration = changedCA(test, configuration, "default")
			configuration.Certificates[0].Env = maps.Clone(configuration.Certificates[0].Env)
			configuration.Certificates[0].Env["FIXTURE_MODE"] = mode
			service := manager.New(configuration, nil)
			for _, force := range []bool{false, true} {
				if err := service.Renew(context.Background(), "example", force); err == nil || !strings.Contains(err.Error(), "use issue") {
					test.Fatalf("renew initialized new CA or lacked remedy: %v", err)
				}
			}
			if err := service.Renew(context.Background(), "", true); err == nil {
				test.Fatal("force renewed unnamed selection")
			}
			if calls, _ := os.ReadFile(trace); string(calls) != "x" {
				test.Fatalf("renew called new CA: %q", calls)
			}
			failure := service.Once(context.Background(), "example")
			if failure == nil {
				test.Fatal("failed selected CA fell back or hid failure")
			}
			var exit *exec.ExitError
			expectedCode := map[string]int{"fail-before": 31, "fail-after": 32, "hook-fail": 34}[mode]
			if !errors.As(failure, &exit) || exit.ExitCode() != expectedCode {
				test.Fatalf("switch failure lost child cause: %v", failure)
			}
			if !reflect.DeepEqual(before, publishedFiles(test, root)) {
				test.Fatal("failed CA switch changed previous valid outputs or recovery")
			}
			if calls, _ := os.ReadFile(trace); string(calls) != "xx" {
				test.Fatalf("failed selected CA used fallback: %q", calls)
			}
		})
	}
}

func TestCASwitchDaemonUsesNewIdentityAndOfficialRenewal(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	configuration = changedCA(test, configuration, "default")
	configuration.Scheduler.RunOnStart = false
	configuration.Certificates[0].RenewDays = 0
	clock := newClock()
	stop := retryDaemon(test, manager.New(configuration, nil), clock)
	request := clock.next(test)
	stop()
	if calls, _ := os.ReadFile(trace); string(calls) != "xx" {
		test.Fatalf("next daemon task waited for old certificate window: %q", calls)
	}
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "renew-skip"
	stop = retryDaemon(test, manager.New(configuration, nil), clock)
	request = clock.next(test)
	clock.advance(request, request.at)
	clock.next(test)
	stop()
	arguments, err := os.ReadFile(trace + ".args")
	if err != nil {
		test.Fatal(err)
	}
	for _, forbidden := range []string{"--renew-force", "--renew-days", "--no-random-sleep", "--ari-disable"} {
		if strings.Contains(string(arguments), forbidden) {
			test.Fatalf("normal task bypassed official renewal: %s", arguments)
		}
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "xxx" {
		test.Fatalf("daemon did not check official renewal once: %q", calls)
	}
}

func TestCASwitchFailureLogsIdentitiesStageAndRemedy(test *testing.T) {
	filename, _, _ := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	configuration = changedCA(test, configuration, "name")
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
	var output bytes.Buffer
	logger, _, err := logging.New(configuration.Logging, &output, io.Discard, configuration.Secrets())
	if err != nil {
		test.Fatal(err)
	}
	err = manager.New(configuration, logger).Once(context.Background(), "example")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 31 {
		test.Fatalf("switch failure lost cause: %v", err)
	}
	found := false
	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			test.Fatal(err)
		}
		if event["msg"] != "task completed" {
			continue
		}
		selected, _ := event["selected_ca"].(map[string]any)
		recorded, _ := event["recorded_ca"].(map[string]any)
		found = event["certificate"] == "example" && event["success"] == false && selected["name"] == "alternate" &&
			recorded["name"] == "primary" && event["failure_stage"] == "once" && event["remedy"] != ""
	}
	if !found || strings.Contains(output.String(), "fixture-secret") || strings.Contains(output.String(), "PRIVATE KEY") {
		test.Fatalf("task boundary lacks safe diagnostics: %s", output.String())
	}
	if strings.Contains(output.String(), `"level":"error"`) {
		test.Fatal("Manager duplicated the caller's final error log")
	}
}

func TestCAAccountFaultDoesNotBlockMatchingDeployOrHealthyCA(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	executable, err := os.Executable()
	if err != nil {
		test.Fatal(err)
	}
	configuration.Lego.Binary = executable
	alternate := configuration.Defaults.CAs[0]
	alternate.Name = "healthy-ca"
	configuration.Defaults.CAs = append(configuration.Defaults.CAs, alternate)
	healthy := configuration.Certificates[0]
	healthy.Name, healthy.CA = "healthy", "healthy-ca"
	healthy.Domains = []string{"healthy.example.com"}
	healthy.Env = maps.Clone(healthy.Env)
	healthy.Deploy = []config.Target{
		{Name: "healthy", Labels: map[string]string{"app": "web"}, Files: map[string]config.File{
			"fullchain": {Path: "/healthy/cert.pem", Mode: 0644},
		}},
	}
	configuration.Certificates = append(configuration.Certificates, healthy)
	configuration, err = config.Load(saveCLIConfig(test, configuration), config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Issue(context.Background(), "healthy"); err != nil {
		test.Fatal(err)
	}
	primary := configuration.Certificates[0]
	root := lego.NativePath(configuration.Storage.Path, primary)
	keyPaths, err := filepath.Glob(filepath.Join(root, "accounts", "*", "*", filepath.Base(root)+".key"))
	if err != nil || len(keyPaths) != 1 {
		test.Fatalf("missing account key: %v %v", keyPaths, err)
	}
	if err := os.Remove(keyPaths[0]); err != nil {
		test.Fatal(err)
	}
	for index := range configuration.Certificates {
		configuration.Certificates[index].Env["FIXTURE_MODE"] = "renew-skip"
	}
	service := manager.New(configuration, nil)
	if err := service.Once(context.Background(), ""); err == nil {
		test.Fatal("broken primary account was hidden")
	}
	trace := primary.Env["FIXTURE_TRACE"]
	if calls, _ := os.ReadFile(trace); string(calls) != "xxx" {
		test.Fatalf("account fault blocked healthy CA: %q", calls)
	}
	if err := service.Deploy(context.Background(), "", true); err != nil {
		test.Fatalf("account fault blocked matching snapshots: %v", err)
	}
	statuses, err := service.Status(context.Background(), "example")
	if err != nil || len(statuses) != 1 || statuses[0].CAMatch != "match" || !statuses[0].MatchesConfiguration ||
		statuses[0].RecordedCA == nil || statuses[0].Deployment.PausedReason != "" {
		test.Fatalf("account fault mislabeled matching materials: %+v %v", statuses, err)
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "xxx" {
		test.Fatalf("deployment attempted account recovery or ACME: %q", calls)
	}
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	if len(fixture.copies["first"]) != 4 || len(fixture.copies["second"]) != 4 {
		test.Fatal("matching snapshots did not reach all healthy targets")
	}
}

func TestCADeploymentRetryAndReconcileCannotReviveOldPolicy(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Docker.WatchEvents = false
	configuration.Docker.ReconcileInterval = time.Hour
	configuration.Scheduler.RunOnStart = false
	configuration.Scheduler.Retry.Jitter = false
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if strings.HasSuffix(request.URL.Path, "/containers/json") {
			http.Error(writer, "temporary deployment failure", http.StatusServiceUnavailable)
			return true
		}
		return false
	}
	clock := newClock()
	service := manager.New(configuration, nil)
	stop := retryDaemon(test, service, clock)
	clock.next(test)
	stop()
	if retry := retryStatus(test, service, "deployment"); retry["next_retry"] == nil {
		test.Fatalf("fixture did not save old deployment retry: %+v", retry)
	}
	configuration = changedCA(test, configuration, "name")
	statuses, err := manager.New(configuration, nil).Status(context.Background(), "example")
	if err != nil || statuses[0].Schedule.NextRetry != nil {
		test.Fatalf("old CA retry remained eligible: %+v %v", statuses, err)
	}
	executable, err := os.Executable()
	if err != nil {
		test.Fatal(err)
	}
	configuration.Lego.Binary = executable
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
	configuration.Scheduler.Retry.Enabled = false
	configuration.Docker.WatchEvents = true
	configuration.Docker.ReconcileInterval = 30 * time.Millisecond
	var eventDelivered atomic.Bool
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if strings.HasSuffix(request.URL.Path, "/events") {
			writer.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(writer, "{\"Type\":\"container\",\"Action\":\"restart\",\"Actor\":{\"ID\":\"first\"}}\n")
			writer.(http.Flusher).Flush()
			eventDelivered.Store(true)
			<-request.Context().Done()
			return true
		}
		return false
	}
	trace := configuration.Certificates[0].Env["FIXTURE_TRACE"]
	core, observed := observer.New(zapcore.InfoLevel)
	service = manager.New(configuration, zap.New(core))
	stop = retryDaemon(test, service, clock)
	clock.next(test)
	eventually(test, eventDelivered.Load)
	eventually(test, func() bool {
		tasks := 0
		for _, event := range observed.FilterMessage("task started").All() {
			if event.ContextMap()["operation"] == "deploy" {
				tasks++
			}
		}
		return tasks >= 3
	})
	stop()
	if retry := retryStatus(test, service, "deployment"); retry["attempts"] != float64(1) || retry["classification"] != "permanent" {
		test.Fatalf("reconcile retried permanent mismatch: %+v", retry)
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "xx" {
		test.Fatalf("event or periodic deployment triggered ACME: %q", calls)
	}
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	if len(fixture.copies) != 0 {
		test.Fatal("event or periodic deployment revived old material")
	}
}

func TestCADeploymentCacheIncludesIdentityEvenForSameCertificate(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	service := manager.New(configuration, nil)
	if err := service.Deploy(context.Background(), "example", false); err != nil {
		test.Fatal(err)
	}
	snapshot, err := service.Snapshot(context.Background(), "example")
	if err != nil {
		test.Fatal(err)
	}
	configuration = changedCA(test, configuration, "name")
	seedNative(test, configuration.Storage.Path, configuration.Certificates[0],
		snapshot.Files["fullchain.pem"], snapshot.Files["chain.pem"], snapshot.Files["privkey.pem"])
	if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
		test.Fatalf("failed to publish trusted selected native material: %v", err)
	}
	if err := manager.New(configuration, nil).Deploy(context.Background(), "example", false); err != nil {
		test.Fatal(err)
	}
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	if len(fixture.copies["first"]) != 6 || len(fixture.copies["second"]) != 6 {
		test.Fatal("new CA reused an old identity deployment success cache")
	}
}

func TestCASwitchCLIFailureCannotPublishThroughDeployment(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	if err := manager.New(configuration, nil).Deploy(context.Background(), "example", false); err != nil {
		test.Fatal(err)
	}
	root := configuration.Storage.Path
	before := publishedFiles(test, root)
	configuration = changedCA(test, configuration, "name")
	executable, err := os.Executable()
	if err != nil {
		test.Fatal(err)
	}
	configuration.Lego.Binary = executable
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "hook-fail"
	var stdout, stderr bytes.Buffer
	if code := cli.Execute(context.Background(), []string{"once", "--config", saveCLIConfig(test, configuration)}, &stdout, &stderr); code == 0 {
		test.Fatal("CLI concealed failed CA switch")
	}
	output := stderr.String() + stdout.String()
	if !strings.Contains(output, `"msg":"deployment paused"`) ||
		!strings.Contains(output, `"reason":"recorded CA or materials differ from current policy"`) ||
		strings.Contains(output, "fixture-secret") {
		test.Fatalf("CLI did not explain safe deployment pause: %s", output)
	}
	if !reflect.DeepEqual(before, publishedFiles(test, root)) {
		test.Fatal("CLI deployment silently published failed CA switch")
	}
	statuses, err := manager.New(configuration, nil).Status(context.Background(), "example")
	if err != nil || statuses[0].CAMatch != "mismatch" || statuses[0].RecordedCA == nil || statuses[0].RecordedCA.Name != "primary" {
		test.Fatalf("status concealed retained published identity: %+v %v", statuses, err)
	}
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	if len(fixture.copies["first"]) != 3 || len(fixture.copies["second"]) != 3 {
		test.Fatal("failed CLI switch changed existing business files")
	}
}
