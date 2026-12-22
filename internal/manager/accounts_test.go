package manager_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/cli"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func reloadFixtureServer(test *testing.T, filename string, configuration *config.Config, server string) {
	test.Helper()
	data, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	data = []byte(strings.ReplaceAll(string(data), configuration.Certificates[0].AccountIdentity().Server(), server))
	if err := os.WriteFile(filename, data, 0600); err != nil {
		test.Fatal(err)
	}
	updated, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	*configuration = *updated
}

func TestAccountFirstUseRetriesAfterManagerPathValidationFailure(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	executable, err := os.Executable()
	if err != nil {
		test.Fatal(err)
	}
	unsupported := filepath.Join(test.TempDir(), "manager with spaces.exe")
	source, err := os.Open(executable)
	if err != nil {
		test.Fatal(err)
	}
	target, err := os.OpenFile(unsupported, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0700)
	if err != nil {
		_ = source.Close()
		test.Fatal(err)
	}
	_, copyErr := io.Copy(target, source)
	if err := errors.Join(copyErr, target.Close(), source.Close()); err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	process := exec.CommandContext(ctx, unsupported, "issue", "--no-deploy", "--config", filename)
	process.Env = append(os.Environ(), "FIXTURE_PROCESS=cli")
	output, err := process.CombinedOutput()
	if err == nil || !bytes.Contains(output, []byte("executable path without whitespace")) {
		test.Fatalf("unsupported Manager path did not fail validation: %v %s", err, output)
	}
	if calls, err := os.ReadFile(trace); !errors.Is(err, os.ErrNotExist) {
		test.Fatalf("path validation started Lego: %q %v", calls, err)
	}
	var stdout, stderr bytes.Buffer
	if code := cli.Execute(ctx, []string{"issue", "--no-deploy", "--config", filename}, &stdout, &stderr); code != 0 {
		test.Fatalf("corrected Manager path cannot retry the same identity: %d %s %s", code, stdout.String(), stderr.String())
	}
	if registrations, _ := os.ReadFile(trace + ".registrations"); string(registrations) != "r" {
		test.Fatalf("retry did not register exactly once: %q", registrations)
	}
}

func TestAccountFirstUseRetriesAfterChildStartFailure(test *testing.T) {
	for _, failure := range []string{"missing executable", "invalid executable"} {
		test.Run(failure, func(test *testing.T) {
			filename, _, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			executable := configuration.Lego.Binary
			configuration.Lego.Binary = filepath.Join(test.TempDir(), "unstartable.exe")
			if failure == "invalid executable" {
				if err := os.WriteFile(configuration.Lego.Binary, []byte("invalid executable"), 0700); err != nil {
					test.Fatal(err)
				}
			}
			expected := "start Lego process"
			if failure == "missing executable" {
				expected = "Lego executable unavailable"
			}
			if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err == nil ||
				!strings.Contains(err.Error(), expected) {
				test.Fatalf("invalid child did not fail at startup: %v", err)
			}
			if calls, err := os.ReadFile(trace); !errors.Is(err, os.ErrNotExist) {
				test.Fatalf("startup failure ran Lego: %q %v", calls, err)
			}
			configuration.Lego.Binary = executable
			if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
				test.Fatalf("corrected child cannot retry the same identity: %v", err)
			}
			if registrations, _ := os.ReadFile(trace + ".registrations"); string(registrations) != "r" {
				test.Fatalf("retry did not register exactly once: %q", registrations)
			}
		})
	}
}

func TestFirstUseAfterLegoClientSetupFailure(test *testing.T) {
	for _, mode := range []string{"client-setup-error", "setup-error-with-account"} {
		test.Run(mode, func(test *testing.T) {
			filename, _, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			configuration.Certificates[0].Env["FIXTURE_MODE"] = mode
			if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err == nil {
				test.Fatal("client setup failure reported success")
			}
			delete(configuration.Certificates[0].Env, "FIXTURE_MODE")
			if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
				test.Fatalf("failed first-use retry: %v", err)
			}
			if registrations, err := os.ReadFile(trace + ".registrations"); err != nil || string(registrations) != "r" {
				test.Fatalf("expected exactly one registration: %q %v", registrations, err)
			}
		})
	}
}

func TestAccountStartedChildFailurePreservesPriorUse(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before-account"
	if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err == nil {
		test.Fatal("failed child reported success")
	}
	delete(configuration.Certificates[0].Env, "FIXTURE_MODE")
	if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err == nil ||
		!strings.Contains(err.Error(), "restore its original backup") {
		test.Fatalf("uncertain prior use was treated as a fresh identity: %v", err)
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "x" {
		test.Fatalf("uncertain prior use restarted Lego: %q", calls)
	}
	if registrations, err := os.ReadFile(trace + ".registrations"); !errors.Is(err, os.ErrNotExist) {
		test.Fatalf("uncertain prior use registered an account: %q %v", registrations, err)
	}
}

func TestUsedAccountChildStartFailurePreservesNativeLossProtection(test *testing.T) {
	configuration, trace, _, _, _ := accountRecoverySetup(test)
	executable := configuration.Lego.Binary
	configuration.Lego.Binary = filepath.Join(test.TempDir(), "invalid.exe")
	if err := os.WriteFile(configuration.Lego.Binary, []byte("invalid executable"), 0700); err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Renew(context.Background(), "example", false); err == nil ||
		!strings.Contains(err.Error(), "start Lego process") {
		test.Fatalf("used account did not fail at child startup: %v", err)
	}
	configuration.Lego.Binary = executable
	root := lego.NativePath(configuration.Storage.Path, configuration.Certificates[0])
	if err := os.RemoveAll(root); err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Renew(context.Background(), "example", false); err == nil {
		test.Fatal("startup failure cleared prior use and permitted replacement registration")
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "x" {
		test.Fatalf("lost used account restarted Lego: %q", calls)
	}
	if registrations, _ := os.ReadFile(trace + ".registrations"); string(registrations) != "r" {
		test.Fatalf("lost used account registered a replacement: %q", registrations)
	}
}

func TestAccountIdentityChangesIsolateRegistration(test *testing.T) {
	for _, change := range []struct{ old, value string }{
		{"name: primary", "name: another"},
		{"admin@example.com", "another@example.com"},
		{"https://acme-v02.api.letsencrypt.org/directory", "https://other.example/directory"},
		{"https://acme-v02.api.letsencrypt.org/directory", "https://acme-v02.api.letsencrypt.org/another-directory"},
		{"key_type: ec256", "key_type: ec384"},
	} {
		test.Run(change.value, func(test *testing.T) {
			filename, dataDirectory, trace := fixtureConfig(test)
			for attempt := 0; attempt < 2; attempt++ {
				var stdout, stderr bytes.Buffer
				if cli.Execute(context.Background(), []string{"issue", "--no-deploy", "--config", filename}, &stdout, &stderr) != 0 {
					test.Fatalf("issue failed: %s %s", stdout.String(), stderr.String())
				}
				if attempt == 0 {
					data, err := os.ReadFile(filename)
					if err != nil {
						test.Fatal(err)
					}
					if err := os.WriteFile(filename, []byte(strings.ReplaceAll(string(data), change.old, change.value)), 0600); err != nil {
						test.Fatal(err)
					}
				}
			}
			expected := "rr"
			if change.old == "key_type: ec256" {
				expected = "r"
			}
			if registrations, err := os.ReadFile(trace + ".registrations"); err != nil || string(registrations) != expected {
				test.Fatalf("registration isolation failed: %q %v", registrations, err)
			}
			accounts, err := filepath.Glob(filepath.Join(dataDirectory, "lego", "*", "accounts", "*", "*", "account.json"))
			if err != nil || len(accounts) != len(expected) {
				test.Fatalf("previous account files were not preserved: %v %v", accounts, err)
			}
		})
	}
}

func TestUsedAccountFaultNeverSilentlyRegistersAgain(test *testing.T) {
	for _, fault := range []string{"missing key", "invalid key", "invalid registration", "wrong identity", "missing marker", "invalid marker", "missing account directory and marker", "future state"} {
		test.Run(fault, func(test *testing.T) {
			filename, dataDirectory, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			worker := manager.New(configuration, nil)
			if err := worker.Issue(context.Background(), "example"); err != nil {
				test.Fatal(err)
			}
			root := lego.NativePath(dataDirectory, configuration.Certificates[0])
			statePath := filepath.Join(dataDirectory, "state", "accounts", filepath.Base(root)+".json")
			accounts, err := filepath.Glob(filepath.Join(root, "accounts", "*", "*", "account.json"))
			if err != nil || len(accounts) != 1 {
				test.Fatalf("account fixture missing: %v %v", accounts, err)
			}
			recordPath := accounts[0]
			keyPath := filepath.Join(filepath.Dir(recordPath), filepath.Base(root)+".key")
			originalRecord, _ := os.ReadFile(recordPath)
			switch fault {
			case "missing key":
				err = os.Remove(keyPath)
			case "invalid key":
				err = os.WriteFile(keyPath, []byte("invalid-private-key"), 0600)
			case "invalid registration", "wrong identity":
				var record map[string]any
				if err := json.Unmarshal(originalRecord, &record); err != nil {
					test.Fatal(err)
				}
				switch fault {
				case "invalid registration":
					record["registration"] = map[string]string{"accountURL": "/relative-account", "status": "valid"}
				case "wrong identity":
					record["email"] = "different@example.com"
				}
				data, _ := json.Marshal(record)
				err = os.WriteFile(recordPath, data, 0600)
			case "missing marker":
				err = os.Remove(statePath)
			case "invalid marker":
				err = os.WriteFile(statePath, []byte("{broken"), 0600)
			case "missing account directory and marker":
				err = errors.Join(os.RemoveAll(filepath.Join(root, "accounts")), os.Remove(statePath))
			case "future state":
				err = os.WriteFile(statePath, []byte(`{"schema_version":99}`), 0600)
			}
			if err != nil {
				test.Fatal(err)
			}
			beforeRecord, _ := os.ReadFile(recordPath)
			beforeKey, _ := os.ReadFile(keyPath)
			if err := worker.Renew(context.Background(), "example", false); err == nil {
				test.Fatal("account fault reached successful ordinary issuance")
			}
			afterRecord, _ := os.ReadFile(recordPath)
			afterKey, _ := os.ReadFile(keyPath)
			if !bytes.Equal(beforeRecord, afterRecord) || !bytes.Equal(beforeKey, afterKey) {
				test.Fatal("account fault destroyed or replaced diagnostic material")
			}
			if calls, _ := os.ReadFile(trace); string(calls) != "x" {
				test.Fatalf("unsafe account reached Lego again: %q", calls)
			}
			if registrations, _ := os.ReadFile(trace + ".registrations"); string(registrations) != "r" {
				test.Fatalf("account fault registered a replacement: %q", registrations)
			}
		})
	}
}

func TestAccountNativeDirectoryLossNeverRegistersReplacement(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	data, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	data = append(data, []byte("  - name: second\n    domains: [second.example.com]\n    env:\n      FIXTURE_PROCESS: lego\n      FIXTURE_TRACE: "+trace+"\n      CF_DNS_API_TOKEN: fixture-secret\n")...)
	if err := os.WriteFile(filename, data, 0600); err != nil {
		test.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if cli.Execute(context.Background(), []string{"issue", "--no-deploy", "--name", "example", "--config", filename}, &stdout, &stderr) != 0 {
		test.Fatal(stderr.String())
	}
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	if err := os.RemoveAll(lego.NativePath(dataDirectory, configuration.Certificates[0])); err != nil {
		test.Fatal(err)
	}
	if cli.Execute(context.Background(), []string{"issue", "--no-deploy", "--name", "second", "--config", filename}, &stdout, &stderr) == 0 {
		test.Fatal("lost native directory silently registered a replacement shared account")
	}
	if registrations, _ := os.ReadFile(trace + ".registrations"); string(registrations) != "r" {
		test.Fatalf("lost account was registered again: %q", registrations)
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "x" {
		test.Fatalf("lost account reached Lego: %q", calls)
	}
	if _, err := os.Stat(filepath.Join(dataDirectory, "certificates", "example", "privkey.pem")); err != nil {
		test.Fatal("previous valid certificate was lost")
	}
}

func TestAccountFirstUseSerializesAcrossRealCLIProcesses(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	data, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	data = append(data, []byte("  - name: second\n    domains: [second.example.com]\n    env:\n      FIXTURE_PROCESS: lego\n      FIXTURE_TRACE: "+trace+"\n      CF_DNS_API_TOKEN: fixture-secret\n")...)
	if err := os.WriteFile(filename, data, 0600); err != nil {
		test.Fatal(err)
	}
	ready, release := filepath.Join(test.TempDir(), "account-ready"), filepath.Join(test.TempDir(), "account-release")
	test.Setenv("FIXTURE_ACCOUNT_READY", ready)
	test.Setenv("FIXTURE_ACCOUNT_RELEASE", release)
	executable, err := os.Executable()
	if err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var firstOutput, secondOutput bytes.Buffer
	first := exec.CommandContext(ctx, executable, "issue", "--no-deploy", "--name", "example", "--config", filename)
	first.Env = append(os.Environ(), "FIXTURE_PROCESS=cli")
	first.Stdout, first.Stderr = &firstOutput, &firstOutput
	if err := first.Start(); err != nil {
		test.Fatal(err)
	}
	firstDone := make(chan error, 1)
	go func() { firstDone <- first.Wait() }()
	waitFor := func(path string) {
		test.Helper()
		for {
			if _, err := os.Stat(path); err == nil {
				return
			}
			select {
			case <-ctx.Done():
				test.Fatalf("process did not reach rendezvous: %v", ctx.Err())
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	waitFor(ready)
	secondReady := filepath.Join(test.TempDir(), "second-ready")
	second := exec.CommandContext(ctx, executable, "issue", "--no-deploy", "--name", "second", "--config", filename)
	second.Env = append(os.Environ(), "FIXTURE_PROCESS=cli", "FIXTURE_CLI_READY="+secondReady)
	second.Stdout, second.Stderr = &secondOutput, &secondOutput
	if err := second.Start(); err != nil {
		test.Fatal(err)
	}
	secondDone := make(chan error, 1)
	go func() { secondDone <- second.Wait() }()
	waitFor(secondReady)
	select {
	case err := <-secondDone:
		test.Fatalf("second process did not wait for account initialization: %v %s", err, secondOutput.String())
	case <-time.After(150 * time.Millisecond):
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "x" {
		test.Fatalf("account lock allowed overlapping first-use subprocesses: %q", calls)
	}
	if err := os.WriteFile(release, []byte("release"), 0600); err != nil {
		test.Fatal(err)
	}
	if err := <-firstDone; err != nil {
		test.Fatalf("first process failed: %v %s", err, firstOutput.String())
	}
	if err := <-secondDone; err != nil {
		test.Fatalf("second process failed: %v %s", err, secondOutput.String())
	}
	if registrations, _ := os.ReadFile(trace + ".registrations"); string(registrations) != "r" {
		test.Fatalf("concurrent first use registered more than once: %q", registrations)
	}
}

func TestWaitingForSharedAccountLockSupportsCancellation(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	data, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	data = append(data, []byte("  - name: second\n    domains: [second.example.com]\n    env:\n      FIXTURE_PROCESS: lego\n      FIXTURE_TRACE: "+trace+"\n      CF_DNS_API_TOKEN: fixture-secret\n")...)
	if err := os.WriteFile(filename, data, 0600); err != nil {
		test.Fatal(err)
	}
	ready, release := filepath.Join(test.TempDir(), "account-ready"), filepath.Join(test.TempDir(), "account-release")
	test.Setenv("FIXTURE_ACCOUNT_READY", ready)
	test.Setenv("FIXTURE_ACCOUNT_RELEASE", release)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	firstContext, cancelFirst := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelFirst()
	firstDone := make(chan error, 1)
	go func() { firstDone <- manager.New(configuration, nil).Issue(firstContext, "example") }()
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case <-firstContext.Done():
			test.Fatal("first process did not acquire the account lock")
		case <-time.After(10 * time.Millisecond):
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := manager.New(configuration, nil).Issue(ctx, "second"); !errors.Is(err, context.DeadlineExceeded) {
		test.Fatalf("account lock ignored cancellation: %v", err)
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "x" {
		test.Fatalf("canceled account waiter started Lego: %q", calls)
	}
	if err := os.WriteFile(release, []byte("release"), 0600); err != nil {
		test.Fatal(err)
	}
	if err := <-firstDone; err != nil {
		test.Fatal(err)
	}
}

func TestLegacySnapshotRetainsUnknownCAProvenance(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	worker := manager.New(configuration, nil)
	if err := worker.Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	policy := configuration.Certificates[0]
	state := filepath.Join(dataDirectory, "state", "example", "certificate.json")
	data, err := os.ReadFile(state)
	if err != nil {
		test.Fatal(err)
	}
	var metadata certificate.Metadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		test.Fatal(err)
	}
	metadata.SchemaVersion, metadata.CA = 1, certificate.CAIdentity{}
	data, _ = json.Marshal(metadata)
	if err := os.WriteFile(state, data, 0600); err != nil {
		test.Fatal(err)
	}
	native := filepath.Join(lego.NativePath(dataDirectory, policy), "certificates")
	for _, suffix := range []string{".crt", ".key", ".issuer.crt"} {
		if err := os.Remove(filepath.Join(native, certificate.NativeName(policy.Name, policy.KeyType)+suffix)); err != nil {
			test.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(dataDirectory, "state", "example", "recovery.pem")); err != nil {
		test.Fatal(err)
	}
	store := certificate.NewStore(dataDirectory, policy)
	recorded, err := store.Inspect(native, time.Now())
	if err != nil || recorded.CA.Name != "" || recorded.MatchesCA(policy) {
		test.Fatalf("legacy provenance was inferred from current configuration: %+v %v", recorded, err)
	}
	if _, err := worker.Snapshot(context.Background(), "example"); err == nil {
		test.Fatal("legacy snapshot was accepted as current CA provenance")
	}
	after, err := os.ReadFile(state)
	if err != nil || !bytes.Equal(data, after) {
		test.Fatal("unknown provenance was rewritten as current identity")
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "x" {
		test.Fatalf("legacy inspection unexpectedly invoked Lego: %q", calls)
	}
	if _, err := os.Stat(state); errors.Is(err, os.ErrNotExist) {
		test.Fatal("legacy snapshot evidence was removed")
	}
}

func TestSharedAccountIssueReusesRegistrationAcrossCertificates(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	data, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	data = append(data, []byte("  - name: second\n    domains: [second.example.com]\n    key_type: ec384\n    env:\n      FIXTURE_PROCESS: lego\n      FIXTURE_TRACE: "+trace+"\n      CF_DNS_API_TOKEN: fixture-secret\n")...)
	if err := os.WriteFile(filename, data, 0600); err != nil {
		test.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		var stdout, stderr bytes.Buffer
		if code := cli.Execute(context.Background(), []string{"issue", "--no-deploy", "--config", filename}, &stdout, &stderr); code != 0 {
			test.Fatalf("issue exit=%d: %s %s", code, stdout.String(), stderr.String())
		}
	}
	registrations, err := os.ReadFile(trace + ".registrations")
	if err != nil || string(registrations) != "r" {
		test.Fatalf("two certificates must share one registration: %q %v", registrations, err)
	}
	first, err := os.ReadFile(filepath.Join(dataDirectory, "certificates", "example", "privkey.pem"))
	if err != nil {
		test.Fatal(err)
	}
	second, err := os.ReadFile(filepath.Join(dataDirectory, "certificates", "second", "privkey.pem"))
	if err != nil || bytes.Equal(first, second) {
		test.Fatalf("certificate private keys must remain independent: %v", err)
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "xx" {
		test.Fatalf("repeat issue must reuse both snapshots: %q", calls)
	}
	for _, name := range []string{"example", "second"} {
		state, err := os.ReadFile(filepath.Join(dataDirectory, "state", name, "certificate.json"))
		if err != nil || !strings.Contains(string(state), `"name":"primary"`) ||
			!strings.Contains(string(state), `"email":"admin@example.com"`) {
			test.Fatalf("snapshot must record its CA identity: %s %v", state, err)
		}
	}
}
