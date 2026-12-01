package manager_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func runPolicyCLI(test *testing.T, filename string, arguments ...string) (int, string) {
	test.Helper()
	executable, err := os.Executable()
	if err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable, append(arguments, "--config", filename)...)
	command.Env = append(os.Environ(), "FIXTURE_PROCESS=cli")
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		test.Fatalf("CLI did not finish: %s", output)
	}
	var failure *exec.ExitError
	if errors.As(err, &failure) {
		return failure.ExitCode(), string(output)
	}
	if err != nil {
		test.Fatal(err)
	}
	return 0, string(output)
}

func startPolicyDaemon(test *testing.T, filename string) func(bool) {
	test.Helper()
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		test.Fatal(err)
	}
	directory := test.TempDir()
	outputPath := filepath.Join(directory, "daemon.log")
	stopPath := filepath.Join(directory, "stop")
	output, err := os.Create(outputPath)
	if err != nil {
		test.Fatal(err)
	}
	command := exec.Command(executable, "daemon", "--config", filename)
	command.Env = append(os.Environ(), "FIXTURE_PROCESS=cli", "FIXTURE_CLI_STOP="+stopPath)
	command.Stdout, command.Stderr = output, output
	if err := command.Start(); err != nil {
		_ = output.Close()
		test.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	stopped := false
	stop := func(kill bool) {
		test.Helper()
		if stopped {
			return
		}
		stopped = true
		if kill {
			_ = command.Process.Kill()
		} else if err := os.WriteFile(stopPath, nil, 0600); err != nil {
			test.Fatal(err)
		}
		select {
		case err := <-done:
			if !kill && err != nil {
				data, _ := os.ReadFile(outputPath)
				test.Errorf("daemon shutdown: %v %s", err, data)
			}
		case <-time.After(15 * time.Second):
			_ = command.Process.Kill()
			test.Error("daemon did not stop")
		}
		_ = output.Close()
	}
	test.Cleanup(func() { stop(true) })
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		data, _ := os.ReadFile(outputPath)
		if strings.Count(string(data), "next check planned") >= len(configuration.Certificates) {
			return stop
		}
		select {
		case err := <-done:
			stopped = true
			_ = output.Close()
			test.Fatalf("daemon failed before readiness: %v %s", err, data)
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	test.Fatal("daemon did not reach its first scheduled wait")
	return stop
}

func policyState(test *testing.T, directory string) map[string][32]byte {
	test.Helper()
	state := make(map[string][32]byte)
	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if filepath.Ext(path) == ".lock" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		state[path] = sha256.Sum256(data)
		return nil
	})
	if err != nil {
		test.Fatal(err)
	}
	return state
}

func TestPolicyOwnershipCLIConflicts(test *testing.T) {
	filename, directory, trace := fixtureConfig(test)
	if code, output := runPolicyCLI(test, filename, "issue", "--no-deploy"); code != 0 {
		test.Fatalf("initial issuance: %d %s", code, output)
	}
	stop := startPolicyDaemon(test, filename)
	data, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	conflicting := filepath.Join(test.TempDir(), "conflicting.yaml")
	if err := os.WriteFile(conflicting, []byte(strings.ReplaceAll(string(data), "admin@example.com", "another@example.com")), 0600); err != nil {
		test.Fatal(err)
	}
	before := policyState(test, directory)
	issued, _ := os.ReadFile(trace)
	for _, operation := range []string{"issue", "once", "renew", "deploy", "daemon"} {
		if code, output := runPolicyCLI(test, conflicting, operation); code != 78 || !strings.Contains(output, "restart") {
			test.Fatalf("%s did not refuse conflicting ownership: %d %s", operation, code, output)
		}
	}
	for _, operation := range []string{"status", "validate"} {
		if code, output := runPolicyCLI(test, conflicting, operation); code != 0 {
			test.Fatalf("read-only %s refused: %d %s", operation, code, output)
		}
	}
	if !maps.Equal(before, policyState(test, directory)) {
		test.Fatal("conflicting or read-only CLI changed managed state")
	}
	afterIssued, _ := os.ReadFile(trace)
	if string(issued) != string(afterIssued) {
		test.Fatal("conflicting CLI invoked Lego")
	}
	for _, operation := range []string{"issue", "once", "renew", "deploy"} {
		if code, output := runPolicyCLI(test, filename, operation); code != 0 {
			test.Fatalf("matching %s refused: %d %s", operation, code, output)
		}
	}
	stop(false)
	if code, output := runPolicyCLI(test, conflicting, "issue", "--no-deploy"); code != 0 {
		test.Fatalf("known stale ownership was not reusable: %d %s", code, output)
	}
}

func TestPolicyOwnershipSurvivesOneOwnerAndReleasesAfterHardDeath(test *testing.T) {
	filename, directory, _ := fixtureConfig(test)
	if code, output := runPolicyCLI(test, filename, "issue", "--no-deploy"); code != 0 {
		test.Fatalf("initial issuance: %d %s", code, output)
	}
	first := startPolicyDaemon(test, filename)
	second := startPolicyDaemon(test, filename)
	data, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	conflicting := filepath.Join(test.TempDir(), "conflicting.yaml")
	if err := os.WriteFile(conflicting, []byte(strings.ReplaceAll(string(data), "name: primary", "name: replacement")), 0600); err != nil {
		test.Fatal(err)
	}
	first(true)
	if code, output := runPolicyCLI(test, conflicting, "issue", "--no-deploy"); code != 78 {
		test.Fatalf("surviving owner lost protection: %d %s", code, output)
	}
	second(true)
	for _, path := range []string{"locks/ca-policy.lock", "locks/ca-policy-admission.lock", "state/ca-policy.json"} {
		if _, err := os.Stat(filepath.Join(directory, path)); err != nil {
			test.Fatalf("persistent ownership evidence disappeared: %v", err)
		}
	}
	replacement := startPolicyDaemon(test, conflicting)
	if code, output := runPolicyCLI(test, conflicting, "once", "--no-deploy"); code != 0 {
		test.Fatalf("dead owners prevented new policy: %d %s", code, output)
	}
	replacement(false)
}

func TestPolicyOwnershipUsesEffectiveIdentityOnly(test *testing.T) {
	filename, directory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Defaults.CAs = append(configuration.Defaults.CAs, config.CAProfile{
		Name: "secondary", Server: "https://other.example/directory", Email: "other@example.com",
	})
	filename = saveCLIConfig(test, configuration)
	if code, output := runPolicyCLI(test, filename, "issue", "--no-deploy"); code != 0 {
		test.Fatalf("initial issuance: %d %s", code, output)
	}
	startPolicyDaemon(test, filename)
	before := policyState(test, directory)
	issued, _ := os.ReadFile(trace)
	for _, variant := range []struct {
		name     string
		change   func(*config.Config)
		conflict bool
	}{
		{"EAB values", func(configuration *config.Config) {
			configuration.Defaults.CAs[0].EAB = config.EAB{Enabled: true, KID: "private-policy-kid", HMAC: "cG9saWN5LXNlY3JldA=="}
		}, false},
		{"EAB files", func(configuration *config.Config) {
			kid, hmac := filepath.Join(test.TempDir(), "kid"), filepath.Join(test.TempDir(), "hmac")
			for path, value := range map[string]string{kid: "private-policy-kid", hmac: "cG9saWN5LXNlY3JldA=="} {
				if err := os.WriteFile(path, []byte(value), 0600); err != nil {
					test.Fatal(err)
				}
			}
			configuration.Defaults.CAs[0].EAB = config.EAB{Enabled: true, KIDFile: kid, HMACFile: hmac}
		}, false},
		{"certificate settings", func(configuration *config.Config) {
			configuration.Certificates[0].Env["CF_DNS_API_TOKEN"] = "rotated-policy-secret"
			configuration.Certificates[0].KeyType = "ec384"
			configuration.Certificates[0].RenewDays++
			configuration.Certificates[0].Domains = []string{"different.example.com"}
		}, false},
		{"unused CA", func(configuration *config.Config) {
			configuration.Defaults.CAs[1].Email = "unused@example.com"
		}, false},
		{"explicit selection after reorder", func(configuration *config.Config) {
			configuration.Certificates[0].CA = "primary"
			configuration.Defaults.CAs[0], configuration.Defaults.CAs[1] = configuration.Defaults.CAs[1], configuration.Defaults.CAs[0]
		}, false},
		{"implicit selection after reorder", func(configuration *config.Config) {
			configuration.Certificates[0].CA = ""
			configuration.Defaults.CAs[0], configuration.Defaults.CAs[1] = configuration.Defaults.CAs[1], configuration.Defaults.CAs[0]
		}, true},
		{"full Directory path", func(configuration *config.Config) {
			configuration.Defaults.CAs[0].Server = "https://acme-v02.api.letsencrypt.org/another-directory"
		}, true},
		{"CA name", func(configuration *config.Config) {
			configuration.Defaults.CAs[0].Name = "renamed"
			configuration.Certificates[0].CA = "renamed"
		}, true},
		{"email", func(configuration *config.Config) {
			configuration.Defaults.CAs[0].Email = "another@example.com"
		}, true},
		{"additional certificate selection", func(configuration *config.Config) {
			configuration.Certificates = append(configuration.Certificates, configuration.Certificates[0])
			configuration.Certificates[1].Name = "additional"
		}, true},
	} {
		test.Run(variant.name, func(test *testing.T) {
			changed := configuration.Snapshot()
			variant.change(changed)
			code, output := runPolicyCLI(test, saveCLIConfig(test, changed), "deploy")
			expected := 0
			if variant.conflict {
				expected = 78
			}
			if code != expected {
				test.Fatalf("effective identity comparison: %d want %d: %s", code, expected, output)
			}
			for _, secret := range []string{"private-policy-kid", "cG9saWN5LXNlY3JldA==", "rotated-policy-secret"} {
				if strings.Contains(output, secret) {
					test.Fatal("ownership diagnostic exposed credentials")
				}
			}
		})
	}
	if !maps.Equal(before, policyState(test, directory)) {
		test.Fatal("identity admission changed managed materials")
	}
	afterIssued, _ := os.ReadFile(trace)
	if string(issued) != string(afterIssued) {
		test.Fatal("identity admission invoked Lego")
	}
}

func TestPolicyOwnershipRefusesTargetAccess(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Docker.Enabled = false
	filename := saveCLIConfig(test, configuration)
	startPolicyDaemon(test, filename)
	var requests atomic.Int32
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		requests.Add(1)
		return false
	}
	configuration.Docker.Enabled = true
	configuration.Defaults.CAs[0].Email = "another@example.com"
	conflicting := saveCLIConfig(test, configuration)
	before := policyState(test, configuration.Storage.Path)
	for _, arguments := range [][]string{{"issue"}, {"once"}, {"renew"}, {"deploy"}, {"deploy", "--force"}, {"daemon"}} {
		if code, output := runPolicyCLI(test, conflicting, arguments...); code != 78 {
			test.Fatalf("conflicting target operation: %d %s", code, output)
		}
	}
	if requests.Load() != 0 || !maps.Equal(before, policyState(test, configuration.Storage.Path)) {
		test.Fatal("conflicting policy touched target adapter or managed materials")
	}
}

func TestPolicyOwnershipPreservesUnknownOrInvalidRecord(test *testing.T) {
	filename, directory, trace := fixtureConfig(test)
	if code, output := runPolicyCLI(test, filename, "issue", "--no-deploy"); code != 0 {
		test.Fatalf("initial issuance: %d %s", code, output)
	}
	path := filepath.Join(directory, "state", "ca-policy.json")
	for _, record := range []string{
		`{"schema_version":99,"certificates":"future-format"}`,
		`{"schema_version":1,"certificates":{}}`,
		`{"schema_version":1,"certificates":{"example":{"name":"primary"}}}`,
		`{"schema_version":1`,
	} {
		if err := os.WriteFile(path, []byte(record), 0600); err != nil {
			test.Fatal(err)
		}
		before := policyState(test, directory)
		issued, _ := os.ReadFile(trace)
		if code, output := runPolicyCLI(test, filename, "issue", "--no-deploy"); code != 78 {
			test.Fatalf("unsafe ownership record accepted: %d %s", code, output)
		}
		if code, output := runPolicyCLI(test, filename, "status"); code != 0 {
			test.Fatalf("unsafe ownership record blocked read-only status: %d %s", code, output)
		}
		afterIssued, _ := os.ReadFile(trace)
		if !maps.Equal(before, policyState(test, directory)) || string(issued) != string(afterIssued) {
			test.Fatal("invalid or future ownership record was rewritten or invoked Lego")
		}
	}
}

func TestPolicyOwnershipCoversManualTaskAndCancellation(test *testing.T) {
	for _, cancelTask := range []bool{false, true} {
		test.Run(map[bool]string{false: "completion", true: "cancellation"}[cancelTask], func(test *testing.T) {
			filename, directory, _ := fixtureConfig(test)
			ready, release := filepath.Join(test.TempDir(), "ready"), filepath.Join(test.TempDir(), "release")
			stop := filepath.Join(test.TempDir(), "stop")
			test.Setenv("FIXTURE_ACCOUNT_READY", ready)
			test.Setenv("FIXTURE_ACCOUNT_RELEASE", release)
			executable, err := os.Executable()
			if err != nil {
				test.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, executable, "issue", "--no-deploy", "--config", filename)
			command.Env = append(os.Environ(), "FIXTURE_PROCESS=cli", "FIXTURE_CLI_STOP="+stop)
			outputPath := filepath.Join(test.TempDir(), "cli.log")
			output, err := os.Create(outputPath)
			if err != nil {
				test.Fatal(err)
			}
			defer output.Close()
			command.Stdout, command.Stderr = output, output
			if err := command.Start(); err != nil {
				test.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- command.Wait() }()
			for {
				if _, err := os.Stat(ready); err == nil {
					break
				}
				select {
				case <-ctx.Done():
					test.Fatal("manual CLI did not enter Lego")
				case <-time.After(10 * time.Millisecond):
				}
			}
			data, err := os.ReadFile(filename)
			if err != nil {
				test.Fatal(err)
			}
			conflicting := filepath.Join(test.TempDir(), "conflicting.yaml")
			if err := os.WriteFile(conflicting, []byte(strings.ReplaceAll(string(data), "admin@example.com", "another@example.com")), 0600); err != nil {
				test.Fatal(err)
			}
			before := policyState(test, directory)
			if code, output := runPolicyCLI(test, conflicting, "deploy"); code != 78 {
				test.Fatalf("manual task did not retain ownership: %d %s", code, output)
			}
			if !maps.Equal(before, policyState(test, directory)) {
				test.Fatal("conflicting command wrote while manual task was active")
			}
			signal := release
			if cancelTask {
				signal = stop
			}
			if err := os.WriteFile(signal, nil, 0600); err != nil {
				test.Fatal(err)
			}
			if err := <-done; ctx.Err() != nil || !cancelTask && err != nil || cancelTask && err == nil {
				data, _ := os.ReadFile(outputPath)
				test.Fatalf("manual CLI failed: %v %s", err, data)
			}
			if err := os.WriteFile(release, nil, 0600); err != nil {
				test.Fatal(err)
			}
			if code, output := runPolicyCLI(test, conflicting, "issue", "--no-deploy"); code != 0 {
				test.Fatalf("finished or canceled manual task retained ownership: %d %s", code, output)
			}
		})
	}
}

func TestManagerRetainsStartupConfiguration(test *testing.T) {
	filename, directory, trace, hmacPath := eabConfiguration(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	service := manager.New(configuration, nil)
	configuration.Storage.Path = filepath.Join(test.TempDir(), "changed")
	configuration.Lego.Binary = "must-not-run"
	configuration.Defaults.CAs[0].Name = "changed"
	configuration.Defaults.CAs[0].EAB.KID = "changed"
	if err := os.WriteFile(hmacPath, []byte("cm90YXRlZA=="), 0600); err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Name = "changed"
	configuration.Certificates[0].Domains[0] = "changed.example.com"
	configuration.Certificates[0].Env["CF_DNS_API_TOKEN"] = "changed-secret"
	if err := service.Issue(context.Background(), "example"); err != nil {
		test.Fatalf("caller changed the manager startup snapshot: %v", err)
	}
	snapshot, err := service.Snapshot(context.Background(), "example")
	if err != nil || snapshot.Metadata.CA.Name != "primary" || snapshot.Metadata.Domains[0] != "*.example.com" {
		test.Fatalf("startup CA and domains were not retained: %+v %v", snapshot, err)
	}
	arguments, err := os.ReadFile(trace + ".args")
	if err != nil || !strings.Contains(string(arguments), "example.com") {
		test.Fatalf("fixture did not issue with the startup configuration: %s %v", arguments, err)
	}
	if _, err := os.Stat(filepath.Join(directory, "state", "example", "certificate.json")); err != nil {
		test.Fatalf("startup storage path was not retained: %v", err)
	}
}
