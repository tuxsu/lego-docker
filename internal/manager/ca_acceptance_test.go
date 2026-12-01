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

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func sharedEABConfiguration(test *testing.T, source string) (string, string, string) {
	test.Helper()
	filename, directory, trace, hmacPath := eabConfiguration(test)
	kidPath := filepath.Join(filepath.Dir(filename), "private-eab-kid")
	test.Setenv("CA07_KID", "private-eab-kid")
	test.Setenv("CA07_HMAC", "c2VjcmV0LWVhYg==")
	if err := os.WriteFile(kidPath, []byte("private-eab-kid\n"), 0600); err != nil {
		test.Fatal(err)
	}
	credentials := map[string]string{
		"values":        "kid: '${CA07_KID}', hmac: '${CA07_HMAC}'",
		"files":         fmt.Sprintf("kid_file: %q, hmac_file: %q", filepath.ToSlash(kidPath), filepath.ToSlash(hmacPath)),
		"mixed":         fmt.Sprintf("kid: '${CA07_KID}', hmac_file: %q", filepath.ToSlash(hmacPath)),
		"reverse mixed": fmt.Sprintf("kid_file: %q, hmac: '${CA07_HMAC}'", filepath.ToSlash(kidPath)),
	}[source]
	if credentials == "" {
		test.Fatal("unknown EAB source")
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	content := strings.Replace(string(data), "kid: private-eab-kid, hmac_file: '"+filepath.ToSlash(hmacPath)+"'", credentials, 1)
	content = strings.Replace(content, "logging: {format: json}", "logging: {format: json, level: error, stacktrace: fatal}", 1)
	content += fmt.Sprintf(`      FIXTURE_EXPECT_EAB_KID: '${CA07_KID}'
      FIXTURE_EXPECT_EAB_HMAC: '${CA07_HMAC}'
  - name: second
    ca: primary
    domains: [second.example.net]
    dns: cloudflare
    key_type: EC384
    renew_days: 75
    cron: "15 4 * * *"
    env:
      FIXTURE_PROCESS: lego
      FIXTURE_TRACE: %q
      FIXTURE_EAB: 'true'
      FIXTURE_EXPECT_EAB_KID: '${CA07_KID}'
      FIXTURE_EXPECT_EAB_HMAC: '${CA07_HMAC}'
      FIXTURE_EXPECT_DNS_TOKEN: second-dns-secret
      CF_DNS_API_TOKEN: second-dns-secret
`, filepath.ToSlash(trace))
	if err := os.WriteFile(filename, []byte(content), 0600); err != nil {
		test.Fatal(err)
	}
	return filename, directory, trace
}

func TestSharedEABAccountAcrossCertificatesRotationAndRecovery(test *testing.T) {
	for _, source := range []string{"values", "files", "mixed", "reverse mixed"} {
		test.Run(source, func(test *testing.T) {
			filename, directory, trace := sharedEABConfiguration(test, source)
			if code, output := runPolicyCLI(test, filename, "issue", "--no-deploy"); code != 0 {
				test.Fatalf("shared EAB first issue: %d %s", code, output)
			}
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			first, second := configuration.Certificates[0], configuration.Certificates[1]
			native := lego.NativePath(directory, first)
			if native != lego.NativePath(directory, second) || certificate.SelectedCA(first) != certificate.SelectedCA(second) ||
				first.KeyType == second.KeyType || first.RenewDays == second.RenewDays || first.Env["CF_DNS_API_TOKEN"] == second.Env["CF_DNS_API_TOKEN"] {
				test.Fatal("shared account lost independent certificate policy")
			}
			records, err := filepath.Glob(filepath.Join(native, "accounts", "*", "*", "account.json"))
			if err != nil || len(records) != 1 {
				test.Fatalf("expected one shared account: %v %v", records, err)
			}
			accountPath := records[0]
			keyPath := filepath.Join(filepath.Dir(accountPath), filepath.Base(native)+".key")
			originalKey, err := os.ReadFile(keyPath)
			if err != nil {
				test.Fatal(err)
			}
			originalRecord, err := os.ReadFile(accountPath)
			if err != nil {
				test.Fatal(err)
			}
			leaves := make(map[string][]byte)
			for _, policy := range configuration.Certificates {
				leaves[policy.Name], err = os.ReadFile(filepath.Join(directory, "certificates", policy.Name, "privkey.pem"))
				if err != nil || bytes.Equal(leaves[policy.Name], originalKey) {
					test.Fatalf("certificate reused account key: %s %v", policy.Name, err)
				}
			}
			if bytes.Equal(leaves[first.Name], leaves[second.Name]) {
				test.Fatal("certificates shared a leaf key")
			}
			data, err := os.ReadFile(filename)
			if err != nil {
				test.Fatal(err)
			}
			if err := os.WriteFile(filename, []byte(strings.ReplaceAll(string(data),
				"FIXTURE_EAB: 'true'\n", "FIXTURE_EAB: 'true'\n      FIXTURE_MODE: renew-skip\n")), 0600); err != nil {
				test.Fatal(err)
			}
			if code, output := runPolicyCLI(test, filename, "once", "--no-deploy"); code != 0 {
				test.Fatalf("shared EAB repeat: %d %s", code, output)
			}
			test.Setenv("CA07_KID", "rotated-eab-kid")
			test.Setenv("CA07_HMAC", "cm90YXRlZC1lYWI=")
			for name, value := range map[string]string{"private-eab-kid": "rotated-eab-kid\n", "private-eab-hmac": "cm90YXRlZC1lYWI=\n"} {
				if err := os.WriteFile(filepath.Join(filepath.Dir(filename), name), []byte(value), 0600); err != nil {
					test.Fatal(err)
				}
			}
			if code, output := runPolicyCLI(test, filename, "once", "--no-deploy"); code != 0 {
				test.Fatalf("rotated EAB repeat: %d %s", code, output)
			}
			if key, _ := os.ReadFile(keyPath); !bytes.Equal(key, originalKey) {
				test.Fatal("EAB rotation replaced account key")
			}
			if record, _ := os.ReadFile(accountPath); !bytes.Equal(record, originalRecord) {
				test.Fatal("EAB rotation replaced account record")
			}
			if err := os.Remove(accountPath); err != nil {
				test.Fatal(err)
			}
			if code, output := runPolicyCLI(test, filename, "renew", "--no-deploy"); code != 0 {
				test.Fatalf("original account recovery with EAB %s: %d %s", source, code, output)
			}
			if key, _ := os.ReadFile(keyPath); !bytes.Equal(key, originalKey) {
				test.Fatal("EAB recovery replaced original account key")
			}
			if registrations, _ := os.ReadFile(trace + ".registrations"); string(registrations) != "r" {
				test.Fatalf("registered replacement shared account: %q", registrations)
			}
			if recoveries, _ := os.ReadFile(trace + ".recoveries"); string(recoveries) != "r" {
				test.Fatalf("recovery did not happen exactly once: %q", recoveries)
			}
			for name, expected := range leaves {
				actual, err := os.ReadFile(filepath.Join(directory, "certificates", name, "privkey.pem"))
				if err != nil || !bytes.Equal(actual, expected) {
					test.Fatalf("EAB rotation or account recovery replaced leaf %s: %v", name, err)
				}
			}
			if calls, _ := os.ReadFile(trace); string(calls) != "xxxxxxxx" {
				test.Fatalf("both certificates did not reach native checks: %q", calls)
			}
			arguments, _ := os.ReadFile(trace + ".args")
			if !strings.Contains(string(arguments), "--cert.name\nsecond.ec384") ||
				!strings.Contains(string(arguments), "--renew-days\n75") || !strings.Contains(string(arguments), "--key-type\nEC384") {
				test.Fatalf("second certificate policy did not reach native Lego: %s", arguments)
			}
		})
	}
}

func TestSharedEABIdentityInvalidatesRetriesAndConflictingProcesses(test *testing.T) {
	filename, directory, trace := sharedEABConfiguration(test, "mixed")
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Issue(context.Background(), ""); err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
	configuration.Scheduler.Retry.Jitter = false
	service := manager.New(configuration, nil)
	clock := newClock()
	stop := retryDaemon(test, service, clock)
	clock.next(test)
	stop()
	statuses, err := service.Status(context.Background(), "example")
	if err != nil || statuses[0].Schedule.NextRetry == nil {
		test.Fatalf("shared EAB did not save retry: %+v %v", statuses, err)
	}
	changed := changedCA(test, configuration.Snapshot(), "email")
	before := policyState(test, directory)
	statuses, err = manager.New(changed, nil).Status(context.Background(), "")
	if err != nil || len(statuses) != 2 {
		test.Fatalf("changed CA status: %+v %v", statuses, err)
	}
	for _, status := range statuses {
		if status.Schedule.NextRetry != nil || status.CAMatch != "mismatch" || status.RecordedCA == nil {
			test.Fatalf("old shared EAB identity remained eligible: %+v", status)
		}
	}
	if !maps.Equal(before, policyState(test, directory)) {
		test.Fatal("CA status changed saved retry state")
	}
	delete(configuration.Certificates[0].Env, "FIXTURE_MODE")
	configuration.Scheduler.RunOnStart = false
	configuration.Scheduler.Cron = "0 0 1 1 *"
	configuration.Scheduler.Retry.Enabled = false
	configuration.Logging.Level = "info"
	filename = saveCLIConfig(test, configuration)
	stopOwner := startPolicyDaemon(test, filename)
	before = policyState(test, directory)
	calls, _ := os.ReadFile(trace)
	conflicting := saveCLIConfig(test, changed)
	for _, command := range [][]string{{"issue", "--no-deploy"}, {"once", "--no-deploy"}, {"renew", "--no-deploy"}, {"deploy", "--force"}, {"daemon"}} {
		if code, output := runPolicyCLI(test, conflicting, command...); code != 78 || !strings.Contains(output, "restart") {
			test.Fatalf("conflicting EAB command %v: %d %s", command, code, output)
		}
	}
	for _, command := range []string{"status", "validate"} {
		if code, output := runPolicyCLI(test, conflicting, command); code != 0 {
			test.Fatalf("read-only EAB command %s: %d %s", command, code, output)
		}
	}
	if !maps.Equal(before, policyState(test, directory)) {
		test.Fatal("conflicting or read-only EAB command wrote business state")
	}
	after, _ := os.ReadFile(trace)
	if !bytes.Equal(calls, after) {
		test.Fatal("conflicting or read-only EAB command invoked Lego")
	}
	stopOwner(false)
}

func TestSharedEABSnapshotsDeployDespiteAccountFaultAndRefuseChangedCA(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	filename, _, _ := sharedEABConfiguration(test, "files")
	shared, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	shared.Docker = configuration.Docker
	for index := range shared.Certificates {
		shared.Certificates[index].Deploy = []config.Target{{
			Name: "web", Labels: map[string]string{"app": "web"},
			Files: map[string]config.File{"fullchain": {Path: fmt.Sprintf("/%s/cert.pem", shared.Certificates[index].Name), Mode: 0644}},
		}}
	}
	service := manager.New(shared, nil)
	if err := service.Issue(context.Background(), ""); err != nil {
		test.Fatal(err)
	}
	native := lego.NativePath(shared.Storage.Path, shared.Certificates[0])
	keys, err := filepath.Glob(filepath.Join(native, "accounts", "*", "*", filepath.Base(native)+".key"))
	if err != nil || len(keys) != 1 {
		test.Fatalf("missing shared EAB key: %v %v", keys, err)
	}
	if err := os.Remove(keys[0]); err != nil {
		test.Fatal(err)
	}
	if err := service.Once(context.Background(), ""); err == nil {
		test.Fatal("missing original shared EAB key was hidden")
	}
	if err := service.Deploy(context.Background(), "", false); err != nil {
		test.Fatalf("account fault blocked matching EAB snapshots: %v", err)
	}
	fixture.mutex.Lock()
	copies := len(fixture.copies["first"]) + len(fixture.copies["second"])
	fixture.mutex.Unlock()
	if copies != 4 {
		test.Fatalf("both snapshots did not deploy to both containers: %d", copies)
	}
	var requests atomic.Int32
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		requests.Add(1)
		http.Error(writer, "changed CA must not reach Docker", http.StatusInternalServerError)
		return true
	}
	changed := changedCA(test, shared, "directory")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := manager.New(changed, nil).Deploy(ctx, "", true); err == nil {
		test.Fatal("force deployment accepted old shared EAB snapshots")
	}
	if requests.Load() != 0 {
		test.Fatal("mismatching EAB deployment initialized Docker")
	}
}
