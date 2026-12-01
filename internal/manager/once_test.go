package manager_test

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/tuxsu/lego-docker/internal/cli"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func TestDefaultAndOnceChooseOneCertificateOperation(test *testing.T) {
	for _, operation := range []string{"", "once"} {
		test.Run(operation, func(test *testing.T) {
			filename, _, trace := fixtureConfig(test)
			arguments := []string{"--config", filename, "--no-deploy"}
			if operation != "" {
				arguments = append(arguments, operation)
			}
			var stdout, stderr bytes.Buffer
			if code := cli.Execute(context.Background(), arguments, &stdout, &stderr); code != 0 {
				test.Fatalf("initial convergence exit=%d: %s %s", code, stdout.String(), stderr.String())
			}
			invocations, _ := os.ReadFile(trace)
			if string(invocations) != "x" {
				test.Fatalf("fresh certificate checked twice: %q", invocations)
			}
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			service := manager.New(configuration, nil)
			before, err := service.Snapshot(context.Background(), "example")
			if err != nil {
				test.Fatal(err)
			}
			test.Setenv("FIXTURE_MODE", "renew-skip")
			stdout.Reset()
			stderr.Reset()
			if code := cli.Execute(context.Background(), arguments, &stdout, &stderr); code != 0 {
				test.Fatalf("existing convergence exit=%d: %s %s", code, stdout.String(), stderr.String())
			}
			invocations, _ = os.ReadFile(trace)
			if string(invocations) != "xx" {
				test.Fatalf("existing certificate not checked once: %q", invocations)
			}
			after, err := service.Snapshot(context.Background(), "example")
			if err != nil || before.Metadata.Fingerprint != after.Metadata.Fingerprint {
				test.Fatalf("not-due material changed: %v", err)
			}
			published, err := os.ReadFile(filepath.Join(configuration.Storage.Path, "certificates", "example", "combined.pem"))
			if err != nil || !bytes.Equal(published, before.Files["combined.pem"]) {
				test.Fatal("convergence changed final material")
			}
		})
	}
}

func TestDefaultAndOnceConvergeThenSkipDeployment(test *testing.T) {
	for _, operation := range []string{"", "once"} {
		test.Run(operation, func(test *testing.T) {
			configuration, fixture := deploymentFixture(test)
			executable, _ := os.Executable()
			configuration.Lego.Binary = executable
			configuration.Storage.Path = test.TempDir()
			trace := filepath.Join(test.TempDir(), "invocations")
			configuration.Certificates[0].Env["FIXTURE_TRACE"] = trace
			filename := saveCLIConfig(test, configuration)
			arguments := []string{"--config", filename, "--name", "example"}
			if operation != "" {
				arguments = append(arguments, operation)
			}
			for round := 0; round < 2; round++ {
				if round == 1 {
					test.Setenv("FIXTURE_MODE", "renew-skip")
				}
				var stdout, stderr bytes.Buffer
				if code := cli.Execute(context.Background(), arguments, &stdout, &stderr); code != 0 {
					test.Fatalf("convergence failed: %s %s", stdout.String(), stderr.String())
				}
				state := deploymentState(test, configuration)
				for _, record := range state.Records {
					if record.Status != "success" || record.Attempts != 1 {
						test.Fatalf("unchanged success was retried: %+v", record)
					}
				}
				fixture.mutex.Lock()
				count := len(fixture.copies["first"]) + len(fixture.copies["second"])
				fixture.mutex.Unlock()
				if count != 6 {
					test.Fatalf("expected one deployment: %d files", count)
				}
			}
			data, _ := os.ReadFile(trace)
			if string(data) != "xx" {
				test.Fatalf("not one certificate operation per round: %q", data)
			}
		})
	}
}

func TestOnceDockerInitializationFailureKeepsIssuedMaterial(test *testing.T) {
	configuration, _ := deploymentFixture(test)
	executable, _ := os.Executable()
	configuration.Lego.Binary = executable
	configuration.Storage.Path = test.TempDir()
	trace := filepath.Join(test.TempDir(), "invocations")
	configuration.Certificates[0].Env["FIXTURE_TRACE"] = trace
	test.Setenv("DOCKER_CERT_PATH", test.TempDir())
	test.Setenv("DOCKER_TLS_VERIFY", "1")
	var stdout, stderr bytes.Buffer
	if code := cli.Execute(context.Background(), []string{"once", "--config", saveCLIConfig(test, configuration)}, &stdout, &stderr); code != 78 {
		test.Fatalf("Docker failure did not propagate: %d %s %s", code, stdout.String(), stderr.String())
	}
	if _, err := manager.New(configuration, nil).Snapshot(context.Background(), "example"); err != nil {
		test.Fatal("Docker initialization failure prevented issuance:", err)
	}
	data, _ := os.ReadFile(trace)
	if string(data) != "x" {
		test.Fatalf("Docker failure triggered another issuance: %q", data)
	}
}

func saveCLIConfig(test *testing.T, configuration *config.Config) string {
	test.Helper()
	data, err := yaml.Marshal(configuration)
	if err != nil {
		test.Fatal(err)
	}
	filename := filepath.Join(test.TempDir(), "config.yaml")
	if err := os.WriteFile(filename, data, 0600); err != nil {
		test.Fatal(err)
	}
	return filename
}

func TestRenewDeploysNewMaterialAndSkipsUnchangedMaterial(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	executable, _ := os.Executable()
	configuration.Lego.Binary = executable
	filename := saveCLIConfig(test, configuration)
	service := manager.New(configuration, nil)
	before, err := service.Snapshot(context.Background(), "example")
	if err != nil {
		test.Fatal(err)
	}
	for _, mode := range []string{"", "renew-skip"} {
		test.Setenv("FIXTURE_MODE", mode)
		var stdout, stderr bytes.Buffer
		if code := cli.Execute(context.Background(), []string{"renew", "--config", filename}, &stdout, &stderr); code != 0 {
			test.Fatalf("renew deployment exit=%d: %s %s", code, stdout.String(), stderr.String())
		}
		after, err := service.Snapshot(context.Background(), "example")
		if err != nil || before.Metadata.Fingerprint == after.Metadata.Fingerprint {
			test.Fatalf("renewal did not publish new material: %v", err)
		}
		fixture.mutex.Lock()
		if len(fixture.copies["first"]) != 3 || len(fixture.copies["second"]) != 3 ||
			fixture.bodies["first"][0] != string(after.Files["fullchain.pem"]) {
			test.Error("new material not deployed exactly once")
		}
		fixture.mutex.Unlock()
	}
	trace, _ := os.ReadFile(configuration.Certificates[0].Env["FIXTURE_TRACE"])
	if string(trace) != "xxx" {
		test.Fatalf("renew did not check once per run: %q", trace)
	}
	arguments, _ := os.ReadFile(configuration.Certificates[0].Env["FIXTURE_TRACE"] + ".args")
	if strings.Contains(string(arguments), "--renew-force") {
		test.Fatal("ordinary renewal was forced")
	}
}

func TestLifecycleNoDeployAndDisabledDockerNeverInitializeClient(test *testing.T) {
	for _, operation := range []string{"", "once", "issue", "renew"} {
		for _, disabled := range []bool{false, true} {
			test.Run(operation+fmt.Sprint(disabled), func(test *testing.T) {
				configuration, fixture := deploymentFixture(test)
				executable, _ := os.Executable()
				configuration.Lego.Binary = executable
				test.Setenv("FIXTURE_MODE", "renew-skip")
				fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
					test.Error("Docker accessed when disabled")
					http.Error(writer, "must not access", 500)
					return true
				}
				configuration.Docker.Enabled = !disabled
				test.Setenv("DOCKER_CERT_PATH", test.TempDir())
				test.Setenv("DOCKER_TLS_VERIFY", "1")
				arguments := []string{"--config", saveCLIConfig(test, configuration)}
				if operation != "" {
					arguments = append(arguments, operation)
				}
				if !disabled {
					arguments = append(arguments, "--no-deploy")
				}
				var stdout, stderr bytes.Buffer
				if code := cli.Execute(context.Background(), arguments, &stdout, &stderr); code != 0 {
					test.Fatalf("Docker initialized: %s %s", stdout.String(), stderr.String())
				}
			})
		}
	}
}

func TestOnceSelectsIssuanceForPolicyDriftWithoutForce(test *testing.T) {
	for _, change := range []string{"domains", "key-type", "server"} {
		test.Run(change, func(test *testing.T) {
			filename, _, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			service := manager.New(configuration, nil)
			if err := service.Once(context.Background(), "example"); err != nil {
				test.Fatal(err)
			}
			switch change {
			case "domains":
				configuration.Certificates[0].Domains = []string{"example.com"}
			case "key-type":
				configuration.Certificates[0].KeyType = "ec384"
			case "server":
				reloadFixtureServer(test, filename, configuration, "https://staging.invalid/directory")
			}
			service = manager.New(configuration, nil)
			if err := service.Once(context.Background(), "example"); err != nil {
				test.Fatal(err)
			}
			snapshot, err := service.Snapshot(context.Background(), "example")
			if err != nil || snapshot.Metadata.Server != configuration.Certificates[0].Server ||
				snapshot.Metadata.KeyType != configuration.Certificates[0].KeyType ||
				len(snapshot.Metadata.Domains) != len(configuration.Certificates[0].Domains) {
				test.Fatalf("drift did not converge: %+v %v", snapshot, err)
			}
			invocations, _ := os.ReadFile(trace)
			if string(invocations) != "xx" {
				test.Fatalf("drift caused multiple attempts: %q", invocations)
			}
			arguments, _ := os.ReadFile(trace + ".args")
			if strings.Contains(string(arguments), "--renew-force") {
				test.Fatal("drift forced renewal")
			}
		})
	}
}

func TestOnceFailureIsolationAndIndependentDeploymentRecovery(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	executable, _ := os.Executable()
	configuration.Lego.Binary = executable
	existing := configuration.Certificates[0]
	trace := existing.Env["FIXTURE_TRACE"]
	broken := existing
	broken.Name, broken.Deploy, broken.Env = "broken", nil, maps.Clone(existing.Env)
	broken.Env["FIXTURE_MODE"], broken.Env["FIXTURE_TRACE"] = "fail-before", trace+"-broken"
	missing := existing
	missing.Name, missing.Deploy, missing.Env = "missing", nil, maps.Clone(existing.Env)
	missing.Env["FIXTURE_MODE"], missing.Env["FIXTURE_TRACE"] = "issue", trace+"-missing"
	configuration.Certificates = []config.Certificate{broken, existing, missing}
	test.Setenv("FIXTURE_MODE", "renew-skip")
	var failed atomic.Bool
	failed.Store(true)
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if failed.Load() && request.Method == http.MethodPut && strings.Contains(request.URL.Path, "/first/") {
			http.Error(writer, "read-only file system", http.StatusInternalServerError)
			return true
		}
		return false
	}
	filename := saveCLIConfig(test, configuration)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if code := cli.Execute(ctx, []string{"once", "--config", filename}, &stdout, &stderr); code != 1 {
		test.Fatalf("partial failure exit=%d: %s %s", code, stdout.String(), stderr.String())
	}
	for path, expected := range map[string]string{trace: "xx", trace + "-broken": "x", trace + "-missing": "x"} {
		data, _ := os.ReadFile(path)
		if string(data) != expected {
			test.Fatalf("not one attempt for %s: %q; %s %s", path, data, stdout.String(), stderr.String())
		}
	}
	service := manager.New(configuration, nil)
	if _, err := service.Snapshot(context.Background(), "missing"); err != nil {
		test.Fatal("failed certificate or Docker blocked healthy issuance:", err)
	}
	before, err := service.Snapshot(context.Background(), "example")
	if err != nil {
		test.Fatal(err)
	}
	fixture.mutex.Lock()
	if len(fixture.copies["second"]) != 3 {
		test.Error("failed container blocked healthy deployment")
	}
	fixture.mutex.Unlock()
	failed.Store(false)
	if err := service.Deploy(ctx, "example", false); err != nil {
		test.Fatal(err)
	}
	fixture.mutex.Lock()
	if len(fixture.copies["first"]) != 3 || len(fixture.copies["second"]) != 3 {
		test.Error("deployment recovery repeated healthy targets or skipped failed targets")
	}
	fixture.mutex.Unlock()
	data, _ := os.ReadFile(trace)
	after, err := service.Snapshot(ctx, "example")
	if err != nil || string(data) != "xx" || after.Metadata.Fingerprint != before.Metadata.Fingerprint {
		test.Fatal("deployment failure triggered ACME or changed local material")
	}
	for _, record := range deploymentState(test, configuration).Records {
		expected := 1
		if record.Container == "first" {
			expected = 2
		}
		if record.Status != "success" || record.Attempts != expected {
			test.Fatalf("incorrect independent recovery result: %+v", record)
		}
	}
}
