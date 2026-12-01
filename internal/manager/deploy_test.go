package manager_test

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/tuxsu/lego-docker/internal/cli"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/deploy"
	"github.com/tuxsu/lego-docker/internal/logging"
	"github.com/tuxsu/lego-docker/internal/manager"
	"github.com/tuxsu/lego-docker/internal/storage"
)

type deploymentHTTP struct {
	mutex  sync.Mutex
	copies map[string][]*tar.Header
	bodies map[string][]string
	remote map[string]map[string]dockerFile
	handle func(http.ResponseWriter, *http.Request) bool
}

type dockerFile struct {
	header tar.Header
	data   []byte
}

func deploymentFixture(test *testing.T) (*config.Config, *deploymentHTTP) {
	test.Helper()
	filename, _, _ := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Issue(context.Background(), ""); err != nil {
		test.Fatal(err)
	}
	configuration.Lego.Binary = filepath.Join(test.TempDir(), "must-never-run")
	for _, name := range []string{"DOCKER_HOST", "DOCKER_CERT_PATH", "DOCKER_TLS_VERIFY"} {
		test.Setenv(name, "")
	}
	test.Setenv("DOCKER_API_VERSION", "invalid-must-negotiate")
	fixture := &deploymentHTTP{copies: make(map[string][]*tar.Header), bodies: make(map[string][]string), remote: make(map[string]map[string]dockerFile)}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/_ping" {
			writer.Header().Set("API-Version", "1.52")
			return
		}
		if !strings.HasPrefix(request.URL.Path, "/v1.52/") {
			test.Errorf("unnegotiated request: %s", request.URL.Path)
		}
		if fixture.handle != nil && fixture.handle(writer, request) {
			return
		}
		fixture.mutex.Lock()
		defer fixture.mutex.Unlock()
		switch {
		case request.URL.Path == "/v1.52/containers/json":
			_, _ = io.WriteString(writer, `[{"Id":"first","Labels":{"app":"web","managed":""}},{"Id":"second","Labels":{"app":"web","managed":""}},{"Id":"wrong","Labels":{"app":"other"}}]`)
		case strings.HasSuffix(request.URL.Path, "/json"):
			id := strings.Split(request.URL.Path, "/")[3]
			_, _ = fmt.Fprintf(writer, `{"Id":%q,"State":{"Running":true,"StartedAt":"2026-11-30T01:02:03Z"}}`, id)
		case request.Method == http.MethodHead:
			stat := map[string]any{"mode": uint32(os.ModeDir | 0755)}
			id := strings.Split(request.URL.Path, "/")[3]
			file, exists := fixture.remote[id][request.URL.Query().Get("path")]
			if exists {
				stat = map[string]any{"name": filepath.Base(file.header.Name), "mode": uint32(file.header.Mode), "size": len(file.data)}
			}
			encoded, _ := json.Marshal(stat)
			writer.Header().Set("X-Docker-Container-Path-Stat", base64.StdEncoding.EncodeToString(encoded))
			if !exists && strings.HasSuffix(request.URL.Query().Get("path"), ".pem") {
				writer.WriteHeader(http.StatusNotFound)
			}
		case request.Method == http.MethodGet && strings.HasSuffix(request.URL.Path, "/archive"):
			id := strings.Split(request.URL.Path, "/")[3]
			file, exists := fixture.remote[id][request.URL.Query().Get("path")]
			if !exists {
				writer.WriteHeader(http.StatusNotFound)
				return
			}
			encoded, _ := json.Marshal(map[string]any{"name": filepath.Base(file.header.Name), "mode": uint32(file.header.Mode), "size": len(file.data)})
			writer.Header().Set("X-Docker-Container-Path-Stat", base64.StdEncoding.EncodeToString(encoded))
			archive := tar.NewWriter(writer)
			header := file.header
			header.Name = filepath.Base(header.Name)
			_ = archive.WriteHeader(&header)
			_, _ = archive.Write(file.data)
			_ = archive.Close()
		case request.Method == http.MethodPut:
			if request.URL.Query().Get("copyUIDGID") != "" {
				test.Error("copy options override per-file ownership")
			}
			id := strings.Split(request.URL.Path, "/")[3]
			reader := tar.NewReader(request.Body)
			for {
				header, err := reader.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					test.Error(err)
					break
				}
				data, _ := io.ReadAll(reader)
				fixture.copies[id] = append(fixture.copies[id], header)
				fixture.bodies[id] = append(fixture.bodies[id], string(data))
				if fixture.remote[id] == nil {
					fixture.remote[id] = make(map[string]dockerFile)
				}
				fixture.remote[id]["/"+strings.TrimPrefix(header.Name, "/")] = dockerFile{header: *header, data: data}
			}
		default:
			http.Error(writer, "unexpected request", http.StatusBadRequest)
		}
	}))
	test.Cleanup(server.Close)
	configuration.Docker.Enabled = true
	configuration.Docker.Host = strings.Replace(server.URL, "http://", "tcp://", 1)
	configuration.Certificates[0].Deploy = []config.Target{
		{Name: "web", Labels: map[string]string{"app": "web", "managed": ""}, Files: map[string]config.File{
			"fullchain": {Path: "/tls/cert.pem", Mode: 0644, UID: 11, GID: 12},
			"key":       {Path: "/tls/key.pem", Mode: 0600, UID: 21, GID: 22},
		}},
		{Name: "combined", Labels: map[string]string{"app": "web", "managed": ""}, Files: map[string]config.File{
			"pem": {Path: "/other/combined.pem", Mode: 0640, UID: 31, GID: 32},
		}},
	}
	return configuration, fixture
}

func deploymentState(test *testing.T, configuration *config.Config) deploy.State {
	test.Helper()
	var state deploy.State
	if err := storage.ReadJSON(filepath.Join(configuration.Storage.Path, "state", "example", "deployments.json"), &state); err != nil {
		test.Fatal(err)
	}
	return state
}

func TestDeployContinuesAfterInspectAndCopyFailures(test *testing.T) {
	for _, stage := range []string{"inspect", "inspect-timeout", "copy"} {
		test.Run(stage, func(test *testing.T) {
			configuration, fixture := deploymentFixture(test)
			fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
				if stage == "inspect-timeout" && request.URL.Path == "/v1.52/containers/first/json" {
					<-request.Context().Done()
					return true
				}
				fail := stage == "inspect" && request.URL.Path == "/v1.52/containers/first/json" ||
					stage == "copy" && request.Method == http.MethodPut && strings.Contains(request.URL.Path, "/first/")
				if fail {
					http.Error(writer, "read-only file system PASSWORD=must-not-persist", http.StatusInternalServerError)
				}
				return fail
			}
			if stage == "inspect-timeout" {
				configuration.Docker.APITimeout = 50 * time.Millisecond
			}
			if err := manager.New(configuration, nil).Deploy(context.Background(), "", true); err == nil || strings.Contains(err.Error(), "must-not-persist") {
				test.Fatalf("expected safe aggregate failure: %v", err)
			}
			fixture.mutex.Lock()
			if len(fixture.copies["second"]) != 3 {
				test.Errorf("healthy container was skipped: %v", fixture.copies)
			}
			fixture.mutex.Unlock()
			state := deploymentState(test, configuration)
			successes := 0
			for _, record := range state.Records {
				if record.Status == "success" {
					successes++
				}
				if strings.Contains(record.Error, "must-not-persist") {
					test.Fatal("daemon error leaked into deployment state")
				}
				if stage == "copy" && record.Container == "first" && !strings.Contains(record.Error, "read-only") {
					test.Fatal("read-only failure has no useful safe diagnosis")
				}
			}
			if successes != 2 {
				test.Fatalf("incorrect independent success records: %+v", state)
			}
		})
	}
}

func TestDeployPendingAndAttemptCounts(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.URL.Path == "/v1.52/containers/json" {
			_, _ = io.WriteString(writer, "[]")
			return true
		}
		return false
	}
	service := manager.New(configuration, nil)
	for attempt := 1; attempt <= 2; attempt++ {
		if err := service.Deploy(context.Background(), "example", true); err != nil {
			test.Fatal(err)
		}
		state := deploymentState(test, configuration)
		if len(state.Records) != 2 {
			test.Fatal(state)
		}
		for _, record := range state.Records {
			if record.Status != "pending" || record.Container != "" || record.Attempts != attempt {
				test.Fatal(record)
			}
		}
	}
}

func TestDeployRefusesUnrecognizedStateBeforeRemoteWrites(test *testing.T) {
	for _, content := range []string{`{"version":2}`, `{"version":0}`, `{}`, `{invalid`, `{"version":1} trailing`, `{"version":1,"records":[{"status":"success"},{"status":"unrecognized"}]}`} {
		test.Run(content, func(test *testing.T) {
			configuration, fixture := deploymentFixture(test)
			filename := filepath.Join(configuration.Storage.Path, "state", "example", "deployments.json")
			if err := storage.WriteFile(filename, []byte(content), 0600); err != nil {
				test.Fatal(err)
			}
			if err := manager.New(configuration, nil).Deploy(context.Background(), "", true); err == nil {
				test.Error("unrecognized deployment state was accepted")
			}
			fixture.mutex.Lock()
			defer fixture.mutex.Unlock()
			if len(fixture.copies) != 0 {
				test.Fatal("copied before validating deployment state")
			}
			current, _ := os.ReadFile(filename)
			if string(current) != content {
				test.Fatal("unrecognized state was overwritten")
			}
		})
	}
}

func TestStatusRejectsInvalidDeploymentStateWithoutMutatingState(test *testing.T) {
	for _, scenario := range []struct {
		name    string
		content string
		state   string
	}{
		{"record status", `{"version":1,"records":[{"status":"success"},{"status":"unrecognized"}]}`, "invalid"},
		{"record shape", `{"version":1,"records":{}}`, "invalid"},
		{"unknown schema", `{"version":2,"records":{}}`, "unsupported_schema"},
		{"missing schema", `{}`, "unsupported_schema"},
		{"invalid JSON", `{invalid`, "invalid"},
		{"trailing data", `{"version":1} trailing`, "invalid"},
	} {
		test.Run(scenario.name, func(test *testing.T) {
			configuration, _ := deploymentFixture(test)
			filename := filepath.Join(configuration.Storage.Path, "state", "example", "deployments.json")
			if err := storage.WriteFile(filename, []byte(scenario.content), 0600); err != nil {
				test.Fatal(err)
			}
			statuses, err := manager.New(configuration, nil).Status(context.Background(), "example")
			if err == nil {
				test.Fatalf("invalid deployment state accepted: %+v", statuses)
			}
			if len(statuses) != 1 || statuses[0].Deployment.State != scenario.state || len(statuses[0].Deployment.Records) != 0 {
				test.Fatalf("invalid deployment state was used or misclassified: %+v", statuses)
			}
			current, err := os.ReadFile(filename)
			if err != nil || string(current) != scenario.content {
				test.Fatalf("invalid deployment state was modified: %s %v", current, err)
			}
		})
	}
}

func TestDeployKeepsCertificateLockedThroughRemoteCopy(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	copyStarted, continueCopy := make(chan struct{}), make(chan struct{})
	var once sync.Once
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.Method == http.MethodPut {
			once.Do(func() {
				close(copyStarted)
				<-continueCopy
			})
		}
		return false
	}
	finished := make(chan error, 1)
	service := manager.New(configuration, nil)
	go func() { finished <- service.Deploy(context.Background(), "", true) }()
	select {
	case <-copyStarted:
	case <-time.After(5 * time.Second):
		test.Fatal("copy never started")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	_, err := service.Snapshot(ctx, "example")
	close(continueCopy)
	if err == nil {
		test.Error("snapshot acquired certificate lock while copy was in progress")
	}
	if err := <-finished; err != nil {
		test.Fatal(err)
	}
	if len(deploymentState(test, configuration).Records) != 4 {
		test.Fatal("deployment state missing after releasing certificate lock")
	}
}

func TestCLIDeploysHealthyCertificatesDespiteOtherCertificateFailure(test *testing.T) {
	for _, operation := range []string{"deploy", "issue", "renew"} {
		test.Run(operation, func(test *testing.T) {
			configuration, fixture := deploymentFixture(test)
			if operation != "deploy" {
				broken := configuration.Certificates[0]
				broken.Name, broken.Deploy = "broken", nil
				configuration.Certificates = append([]config.Certificate{broken}, configuration.Certificates...)
			}
			data, err := yaml.Marshal(configuration)
			if err != nil {
				test.Fatal(err)
			}
			filename := filepath.Join(test.TempDir(), "config.yaml")
			if err := os.WriteFile(filename, data, 0600); err != nil {
				test.Fatal(err)
			}
			arguments := []string{operation, "--config", filename}
			expected := 78
			if operation == "deploy" {
				arguments, expected = append(arguments, "--force"), 0
			}
			var stdout, stderr bytes.Buffer
			if code := cli.Execute(context.Background(), arguments, &stdout, &stderr); code != expected {
				test.Errorf("exit %d: %s %s", code, stdout.String(), stderr.String())
			}
			fixture.mutex.Lock()
			defer fixture.mutex.Unlock()
			if len(fixture.copies["first"]) != 3 || len(fixture.copies["second"]) != 3 {
				test.Errorf("healthy certificates were not deployed: %s %s", stdout.String(), stderr.String())
			}
		})
	}
}

func TestDeployDisabledAndNoDeployNeverInitializeDocker(test *testing.T) {
	for _, operation := range []string{"disabled-deploy", "no-deploy"} {
		test.Run(operation, func(test *testing.T) {
			configuration, fixture := deploymentFixture(test)
			fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
				test.Error("Docker accessed when deployment disabled")
				writer.WriteHeader(500)
				return true
			}
			configuration.Docker.Enabled = operation != "disabled-deploy"
			test.Setenv("DOCKER_CERT_PATH", test.TempDir())
			test.Setenv("DOCKER_TLS_VERIFY", "1")
			data, _ := yaml.Marshal(configuration)
			filename := filepath.Join(test.TempDir(), "config.yaml")
			if err := os.WriteFile(filename, data, 0600); err != nil {
				test.Fatal(err)
			}
			arguments := []string{"deploy", "--force", "--config", filename}
			if operation == "no-deploy" {
				arguments = []string{"issue", "--no-deploy", "--config", filename}
			}
			var stdout, stderr bytes.Buffer
			if code := cli.Execute(context.Background(), arguments, &stdout, &stderr); code != 0 {
				test.Fatalf("Docker initialized: %s %s", stdout.String(), stderr.String())
			}
		})
	}
}

func TestDeployWithoutTargetsDoesNotInitializeDocker(test *testing.T) {
	configuration, _ := deploymentFixture(test)
	configuration.Certificates[0].Deploy = nil
	test.Setenv("DOCKER_CERT_PATH", test.TempDir())
	test.Setenv("DOCKER_TLS_VERIFY", "1")
	if err := manager.New(configuration, nil).Deploy(context.Background(), "", true); err != nil {
		test.Fatalf("Docker initialized with no selected deployment targets: %v", err)
	}
}

func TestDeployMissingSnapshotDoesNotIssueOrBlockHealthyCertificate(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	missing := configuration.Certificates[0]
	missing.Name = "missing"
	configuration.Certificates = append([]config.Certificate{missing}, configuration.Certificates...)
	err := manager.New(configuration, nil).Deploy(context.Background(), "", true)
	if err == nil || !strings.Contains(err.Error(), "missing") {
		test.Fatalf("missing snapshot was accepted: %v", err)
	}
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	if len(fixture.copies["first"]) != 3 || len(fixture.copies["second"]) != 3 {
		test.Fatal("missing snapshot blocked a healthy certificate")
	}
}

func execOutput(test *testing.T, writer http.ResponseWriter, request *http.Request, streams ...string) {
	test.Helper()
	_, _ = io.Copy(io.Discard, request.Body)
	connection, buffer, err := writer.(http.Hijacker).Hijack()
	if err != nil {
		test.Error(err)
		return
	}
	defer connection.Close()
	_, _ = buffer.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: tcp\r\nContent-Type: application/vnd.docker.raw-stream\r\n\r\n")
	for index, output := range streams {
		var frame [8]byte
		frame[0] = byte(index + 1)
		binary.BigEndian.PutUint32(frame[4:], uint32(len(output)))
		_, _ = buffer.Write(frame[:])
		_, _ = buffer.WriteString(output)
	}
	_ = buffer.Flush()
}

func TestDeployCommandsStopOnlyFailedTargetAndDrainBoundedSharedLogs(test *testing.T) {
	for _, commandOutput := range []bool{true, false} {
		test.Run(fmt.Sprint(commandOutput), func(test *testing.T) {
			configuration, fixture := deploymentFixture(test)
			configuration.Logging.CommandOutput = commandOutput
			configuration.Logging.MaxLineBytes = 80
			configuration.Logging.Stacktrace = "none"
			configuration.Certificates[0].Deploy[0].ExecUser = "33:44"
			configuration.Certificates[0].Deploy[0].Commands = [][]string{{"check", "literal ; $HOME"}, {"reload"}}
			configuration.Certificates[0].Deploy[1].Commands = [][]string{{"combined"}}
			var mutex sync.Mutex
			var commands []string
			fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
				switch {
				case strings.HasSuffix(request.URL.Path, "/exec"):
					var options struct {
						Cmd  []string
						User string
					}
					if err := json.NewDecoder(request.Body).Decode(&options); err != nil {
						test.Error(err)
					}
					id := strings.Split(request.URL.Path, "/")[3]
					fixture.mutex.Lock()
					copied := len(fixture.copies[id])
					fixture.mutex.Unlock()
					if copied == 0 {
						test.Error("command ran before copying files")
					}
					if options.Cmd[0] == "check" && (len(options.Cmd) != 2 || options.Cmd[1] != "literal ; $HOME" || options.User != "33:44") {
						test.Errorf("argv/user changed: %+v", options)
					}
					mutex.Lock()
					commands = append(commands, id+":"+options.Cmd[0])
					mutex.Unlock()
					_, _ = fmt.Fprintf(writer, `{"Id":%q}`, id+"-"+options.Cmd[0])
					return true
				case strings.HasSuffix(request.URL.Path, "/start"):
					execOutput(test, writer, request, "stdout fixture-secret\n"+strings.Repeat(strings.Repeat("x", 128)+"\n", 2000), "stderr\n"+strings.Repeat(strings.Repeat("y", 128)+"\n", 2000))
					return true
				case strings.Contains(request.URL.Path, "/exec/") && strings.HasSuffix(request.URL.Path, "/json"):
					code := 0
					if strings.Contains(request.URL.Path, "/first-check/") {
						code = 7
					}
					_, _ = fmt.Fprintf(writer, `{"Running":false,"ExitCode":%d}`, code)
					return true
				}
				return false
			}
			var output bytes.Buffer
			logger, _, err := logging.New(configuration.Logging, &output, &output, configuration.Secrets())
			if err != nil {
				test.Fatal(err)
			}
			if err := manager.New(configuration, logger).Deploy(context.Background(), "", true); err == nil {
				test.Fatal("nonzero command exit reported success")
			}
			mutex.Lock()
			actual := strings.Join(commands, ",")
			mutex.Unlock()
			expected := "first:check,second:check,second:reload,first:combined,second:combined"
			if actual != expected {
				test.Fatalf("commands: %s", actual)
			}
			if strings.Contains(output.String(), "fixture-secret") {
				test.Fatal("shared logger did not redact configured secret")
			}
			if output.Len() > 2<<20 {
				test.Fatalf("unbounded command logs: %d bytes", output.Len())
			}
			if strings.Contains(output.String(), "stdout") != commandOutput || strings.Contains(output.String(), "stderr") != commandOutput {
				test.Fatal("command_output did not control both streams")
			}
			state := deploymentState(test, configuration)
			if len(state.Records) != 4 || state.Records[0].Status != "failed" || state.Records[1].Status != "success" ||
				state.Records[2].Status != "success" || state.Records[3].Status != "success" {
				test.Fatalf("wrong independent command results: %+v", state)
			}
		})
	}
}

func TestDeployTimeoutRecordsUncertainWithoutClaimingRemoteKill(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Docker.ExecTimeout = 80 * time.Millisecond
	configuration.Certificates[0].Deploy[0].Commands = [][]string{{"reload"}}
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		switch {
		case strings.HasSuffix(request.URL.Path, "/exec"):
			id := strings.Split(request.URL.Path, "/")[3]
			_, _ = fmt.Fprintf(writer, `{"Id":%q}`, id)
			return true
		case request.URL.Path == "/v1.52/exec/first/start":
			_, _ = io.Copy(io.Discard, request.Body)
			connection, buffer, err := writer.(http.Hijacker).Hijack()
			if err != nil {
				test.Error(err)
				return true
			}
			defer connection.Close()
			_, _ = buffer.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			_ = buffer.Flush()
			var data [1]byte
			_, _ = connection.Read(data[:])
			return true
		case request.URL.Path == "/v1.52/exec/second/start":
			execOutput(test, writer, request)
			return true
		case strings.Contains(request.URL.Path, "/exec/"):
			_, _ = io.WriteString(writer, `{"Running":false,"ExitCode":0}`)
			return true
		}
		return false
	}
	err := manager.New(configuration, nil).Deploy(context.Background(), "", true)
	if !errors.Is(err, context.DeadlineExceeded) {
		test.Fatalf("timeout cause lost: %v", err)
	}
	state := deploymentState(test, configuration)
	if len(state.Records) != 4 || state.Records[0].Status != "uncertain" || !strings.Contains(state.Records[0].Error, "termination is not guaranteed") {
		test.Fatalf("timeout claimed success or termination: %+v", state)
	}
	for _, record := range state.Records[1:] {
		if record.Status != "success" {
			test.Fatalf("exec timeout blocked independent target: %+v", record)
		}
	}
}

func secondDeploymentCertificate(test *testing.T, configuration *config.Config) {
	test.Helper()
	policy := configuration.Certificates[0]
	policy.Name, policy.Deploy = "other", nil
	configuration.Certificates = append(configuration.Certificates, policy)
	executable, _ := os.Executable()
	configuration.Lego.Binary = executable
	if err := manager.New(configuration, nil).Issue(context.Background(), "other"); err != nil {
		test.Fatal(err)
	}
	policy.Deploy = []config.Target{{Name: "other", Labels: map[string]string{"app": "web", "managed": ""}, Files: map[string]config.File{
		"pem": {Path: "/second/combined.pem", Mode: 0600, UID: 33, GID: 44},
	}}}
	configuration.Certificates[1] = policy
	configuration.Lego.Binary = filepath.Join(test.TempDir(), "must-never-run")
}

func TestDeployConcurrencySlotPrecedesCertificateLock(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	secondDeploymentCertificate(test, configuration)
	configuration.Scheduler.Concurrency = 1
	started, proceed, secondList := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var lists atomic.Int32
	var once sync.Once
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.URL.Path == "/v1.52/containers/json" && lists.Add(1) == 2 {
			close(secondList)
		}
		if request.Method == http.MethodPut {
			once.Do(func() { close(started); <-proceed })
		}
		return false
	}
	service := manager.New(configuration, nil)
	first := make(chan error, 1)
	go func() { first <- service.Deploy(context.Background(), "example", true) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		test.Fatal("first deployment did not start")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	second := make(chan error, 1)
	go func() { second <- service.Deploy(ctx, "other", true) }()
	select {
	case <-secondList:
		test.Error("second deployment entered Docker before acquiring global concurrency slot")
	case <-ctx.Done():
	}
	close(proceed)
	if err := <-first; err != nil {
		test.Fatal(err)
	}
	if err := <-second; !errors.Is(err, context.DeadlineExceeded) {
		test.Fatalf("concurrency-slot cancellation cause lost: %v", err)
	}
}

func TestDeployContainerLockSerializesDifferentCertificatesAcrossProcesses(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	secondDeploymentCertificate(test, configuration)
	started, proceed, childListed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var blocked atomic.Bool
	var lists atomic.Int32
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.URL.Path == "/v1.52/containers/json" && lists.Add(1) == 2 {
			close(childListed)
		}
		if request.Method == http.MethodPut && blocked.CompareAndSwap(false, true) {
			close(started)
			<-proceed
		}
		return false
	}
	first := make(chan error, 1)
	go func() { first <- manager.New(configuration, nil).Deploy(context.Background(), "example", true) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		test.Fatal("first copy did not start")
	}
	data, _ := yaml.Marshal(configuration)
	filename := filepath.Join(test.TempDir(), "child.yaml")
	if err := os.WriteFile(filename, data, 0600); err != nil {
		test.Fatal(err)
	}
	executable, _ := os.Executable()
	child := exec.Command(executable, "deploy", "--force", "--name", "other", "--config", filename)
	child.Env = append(os.Environ(), "FIXTURE_PROCESS=cli")
	var output bytes.Buffer
	child.Stdout, child.Stderr = &output, &output
	if err := child.Start(); err != nil {
		test.Fatal(err)
	}
	childDone := make(chan error, 1)
	go func() { childDone <- child.Wait() }()
	select {
	case <-childListed:
	case <-time.After(5 * time.Second):
		close(proceed)
		_ = child.Process.Kill()
		test.Fatalf("child did not discover containers: %s", output.String())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	_, err := manager.New(configuration, nil).Snapshot(ctx, "other")
	if !errors.Is(err, context.DeadlineExceeded) {
		test.Errorf("child did not hold its own certificate lock while waiting for the shared container lock: %v", err)
	}
	fixture.mutex.Lock()
	if len(fixture.copies) != 0 {
		test.Error("child copied while another process held container lock")
	}
	fixture.mutex.Unlock()
	close(proceed)
	if err := <-first; err != nil {
		test.Fatal(err)
	}
	select {
	case err := <-childDone:
		if err != nil {
			test.Fatalf("child deployment failed: %v %s", err, output.String())
		}
	case <-time.After(5 * time.Second):
		_ = child.Process.Kill()
		test.Fatal("child did not finish after lock was released")
	}
	var state deploy.State
	if err := storage.ReadJSON(filepath.Join(configuration.Storage.Path, "state", "other", "deployments.json"), &state); err != nil || len(state.Records) != 2 {
		test.Fatalf("child did not commit independent state: %+v %v", state, err)
	}
}

func TestDeployForceCopiesEveryTargetAndContainerWithoutLego(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	if err := manager.New(configuration, nil).Deploy(context.Background(), "", true); err != nil {
		test.Fatal(err)
	}
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	if len(fixture.copies) != 2 {
		test.Fatalf("expected both matching containers, got %v", fixture.copies)
	}
	for _, id := range []string{"first", "second"} {
		headers := fixture.copies[id]
		if len(headers) != 3 {
			test.Fatalf("%s received %d files", id, len(headers))
		}
		for index, header := range headers {
			expected := map[string]string{
				"tls/cert.pem":       "644:11:12:CERTIFICATE",
				"tls/key.pem":        "600:21:22:PRIVATE KEY",
				"other/combined.pem": "640:31:32:CERTIFICATE",
			}[header.Name]
			block := "CERTIFICATE"
			if strings.Contains(fixture.bodies[id][index], "BEGIN PRIVATE KEY") && header.Name == "tls/key.pem" {
				block = "PRIVATE KEY"
			}
			if actual := fmt.Sprintf("%o:%d:%d:%s", header.Mode, header.Uid, header.Gid, block); actual != expected {
				test.Fatalf("incorrect tar header %s: %s, expected %s", header.Name, actual, expected)
			}
		}
	}
	state, err := os.ReadFile(filepath.Join(configuration.Storage.Path, "state", "example", "deployments.json"))
	if err != nil {
		test.Fatal(err)
	}
	var saved struct {
		Version int `json:"version"`
		Records []struct {
			Status    string `json:"status"`
			Attempts  int    `json:"attempts"`
			StartedAt string `json:"started_at"`
		} `json:"records"`
	}
	if err := json.Unmarshal(state, &saved); err != nil || saved.Version != 1 || len(saved.Records) != 4 {
		test.Fatalf("invalid state: %s, %v", state, err)
	}
	for _, record := range saved.Records {
		if record.Status != "success" || record.Attempts != 1 || record.StartedAt != "2026-11-30T01:02:03Z" {
			test.Fatalf("incorrect record: %+v", record)
		}
	}
}
