package manager_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func fixtureAccountRecord(options map[string][]string) []byte {
	record, _ := json.Marshal(map[string]any{
		"id": options["--account-id"][0], "email": options["--email"][0], "server": options["--server"][0],
		"keyType": "EC256", "origin": "command", "registration": map[string]string{"accountURL": "https://fixture.invalid/account/1", "status": "valid"},
	})
	return record
}

func TestExistingAccountAcceptsLiteralOfficialV5Record(test *testing.T) {
	configuration, trace, path, _, _ := accountRecoverySetup(test)
	record := fmt.Sprintf(`{"id":%q,"email":"admin@example.com","keyType":"EC256","server":"https://acme-v02.api.letsencrypt.org/directory","origin":"command","registration":{"status":"valid","contact":["mailto:admin@example.com"],"orders":"https://fixture.invalid/account/1/orders","accountURL":"https://fixture.invalid/account/1"}}`, filepath.Base(filepath.Dir(path)))
	if err := os.WriteFile(path, []byte(record), 0600); err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Renew(context.Background(), "example", false); err != nil {
		test.Fatal(err)
	}
	if recoveries, err := os.ReadFile(trace + ".recoveries"); !errors.Is(err, os.ErrNotExist) {
		test.Fatalf("valid official account triggered recovery: %q %v", recoveries, err)
	}
	if registrations, _ := os.ReadFile(trace + ".registrations"); string(registrations) != "r" {
		test.Fatalf("valid official account registered a replacement: %q", registrations)
	}
}

func TestUnknownRecoveryEvidenceNeverRegistersFreshAccount(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(lego.NativePath(dataDirectory, configuration.Certificates[0]), ".account-recovery"), 0700); err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err == nil {
		test.Fatal("unknown recovery evidence was treated as a fresh identity")
	}
	if calls, err := os.ReadFile(trace); !errors.Is(err, os.ErrNotExist) {
		test.Fatalf("unknown recovery evidence invoked Lego: %q %v", calls, err)
	}
}

func TestAccountFaultDoesNotBlockHealthyCA(test *testing.T) {
	configuration, trace, _, keyPath, _ := accountRecoverySetup(test)
	if err := os.WriteFile(keyPath, []byte("broken-key"), 0600); err != nil {
		test.Fatal(err)
	}
	filename := filepath.Join(filepath.Dir(trace), "config.yaml")
	source, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	source = []byte(strings.Replace(string(source), "cas: [{name: primary,", "cas: [{name: healthy, email: healthy@example.com, server: 'https://healthy.invalid/directory'}, {name: primary,", 1))
	source = []byte(strings.Replace(string(source), "  - name: example\n", "  - name: example\n    ca: primary\n", 1))
	source = append(source, []byte("  - name: healthy\n    domains: [healthy.example.com]\n    ca: healthy\n    env:\n      FIXTURE_PROCESS: lego\n      FIXTURE_TRACE: "+trace+"\n      CF_DNS_API_TOKEN: fixture-secret\n")...)
	if err := os.WriteFile(filename, source, 0600); err != nil {
		test.Fatal(err)
	}
	configuration, err = config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	worker := manager.New(configuration, nil)
	if err := worker.Issue(context.Background(), "healthy"); err != nil {
		test.Fatal(err)
	}
	if err := worker.Renew(context.Background(), "", false); err == nil {
		test.Fatal("account fault was hidden")
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "xxx" {
		test.Fatalf("batch did not continue renewing healthy CA: %q", calls)
	}
	if _, err := worker.Snapshot(context.Background(), "healthy"); err != nil {
		test.Fatal(err)
	}
	if registrations, _ := os.ReadFile(trace + ".registrations"); string(registrations) != "rr" {
		test.Fatalf("healthy CA did not register independently: %q", registrations)
	}
}

func accountRecoveryFixture(options map[string][]string, arguments []string) int {
	if len(options["--private-key"]) != 1 || len(options["--path"]) != 1 ||
		len(options["--account-id"]) != 1 || options["--account-id"][0] != os.Getenv("MANAGER_ACCOUNT_ID") ||
		len(options["--server"]) != 1 || options["--server"][0] != os.Getenv("MANAGER_SERVER") ||
		len(options["--email"]) != 1 || options["--email"][0] != os.Getenv("MANAGER_CA_EMAIL") ||
		len(options) != 5 {
		return 51
	}
	if input, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil || input != "Y\n" {
		return 51
	}
	trace := os.Getenv("FIXTURE_TRACE")
	record, err := os.OpenFile(trace+".recoveries", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return 52
	}
	_, writeErr := record.Write([]byte("r"))
	if errors.Join(writeErr, record.Close()) != nil ||
		os.WriteFile(trace+".recovery-args", []byte(strings.Join(arguments, "\n")), 0600) != nil {
		return 52
	}
	mode := os.Getenv("FIXTURE_RECOVERY_MODE")
	if mode == "rendezvous" {
		if os.WriteFile(trace+".recovery-ready", []byte("ready"), 0600) != nil {
			return 53
		}
		for {
			if _, err := os.Stat(os.Getenv("FIXTURE_ACCOUNT_RELEASE")); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if mode == "wait" {
		executable, _ := os.Executable()
		descendant := exec.Command(executable)
		descendant.Env = append(os.Environ(), "FIXTURE_PROCESS=descendant")
		if descendant.Start() != nil {
			return 53
		}
		if os.WriteFile(trace+".recovery-ready", []byte("ready"), 0600) != nil {
			return 53
		}
		for {
			time.Sleep(time.Second)
		}
	}
	if mode == "fail" {
		return 54
	}
	server, err := url.Parse(options["--server"][0])
	if err != nil {
		return 55
	}
	host := strings.NewReplacer(":", "_", "/", "_", "\\", "_").Replace(server.Host)
	accountID := options["--account-id"][0]
	account := filepath.Join(options["--path"][0], "accounts", host, accountID)
	key, err := os.ReadFile(options["--private-key"][0])
	if err != nil || os.MkdirAll(account, 0700) != nil {
		return 55
	}
	if mode == "replacement-key" {
		_, _, key, err = material(nil)
		if err != nil {
			return 55
		}
	}
	if mode == "normalize-key" {
		block, _ := pem.Decode(key)
		privateKey, parseErr := x509.ParseECPrivateKey(block.Bytes)
		if parseErr != nil {
			return 55
		}
		encoded, encodeErr := x509.MarshalPKCS8PrivateKey(privateKey)
		if encodeErr != nil {
			return 55
		}
		key = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded})
	}
	if os.WriteFile(filepath.Join(account, accountID+".key"), key, 0600) != nil {
		return 55
	}
	if mode == "key-saved-then-fail" {
		return 55
	}
	if os.WriteFile(filepath.Join(account, "account.json"), fixtureAccountRecord(options), 0600) != nil {
		return 55
	}
	if mode == "saved-then-fail" {
		return 56
	}
	if mode == "saved-then-wait" {
		if os.WriteFile(trace+".recovery-saved", []byte("saved"), 0600) != nil {
			return 56
		}
		for {
			time.Sleep(time.Second)
		}
	}
	return 0
}

func TestCompletedRecoveryWorkspaceSurvivesCancellationWithoutRepeatingRecovery(test *testing.T) {
	configuration, trace, path, keyPath, originalKey := accountRecoverySetup(test)
	if err := os.Remove(path); err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Env["FIXTURE_RECOVERY_MODE"] = "saved-then-wait"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- manager.New(configuration, nil).Renew(ctx, "example", false) }()
	for {
		if _, err := os.Stat(trace + ".recovery-saved"); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			test.Fatal("recovery did not save its workspace")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		test.Fatalf("recovery ignored cancellation: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		test.Fatalf("canceled recovery promoted account JSON: %v", err)
	}
	delete(configuration.Certificates[0].Env, "FIXTURE_RECOVERY_MODE")
	if err := manager.New(configuration, nil).Renew(context.Background(), "example", false); err != nil {
		test.Fatal(err)
	}
	if recoveries, _ := os.ReadFile(trace + ".recoveries"); string(recoveries) != "r" {
		test.Fatalf("retry repeated an already saved recovery: %q", recoveries)
	}
	if key, _ := os.ReadFile(keyPath); !bytes.Equal(key, originalKey) {
		test.Fatal("resumed recovery replaced the original key")
	}
}

func accountRecoverySetup(test *testing.T) (*config.Config, string, string, string, []byte) {
	test.Helper()
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	accounts, err := filepath.Glob(filepath.Join(lego.NativePath(dataDirectory, configuration.Certificates[0]), "accounts", "*", "*", "account.json"))
	if err != nil || len(accounts) != 1 {
		test.Fatalf("missing account: %v %v", accounts, err)
	}
	key := filepath.Join(filepath.Dir(accounts[0]), filepath.Base(lego.NativePath(dataDirectory, configuration.Certificates[0]))+".key")
	originalKey, err := os.ReadFile(key)
	if err != nil {
		test.Fatal(err)
	}
	return configuration, trace, accounts[0], key, originalKey
}

func TestSharedAccountRecoveryPreservesOriginalIdentityAndKey(test *testing.T) {
	for _, fault := range []string{"missing record", "missing registration", "damaged record", "empty record", "whitespace record", "normalized key", "saved recovery then error"} {
		test.Run(fault, func(test *testing.T) {
			configuration, trace, path, keyPath, originalKey := accountRecoverySetup(test)
			var damaged []byte
			if fault == "damaged record" || fault == "empty record" || fault == "whitespace record" {
				switch fault {
				case "damaged record":
					damaged = []byte("{broken")
				case "empty record":
					damaged = []byte{}
				case "whitespace record":
					damaged = []byte(" \t\r\n")
				}
				if err := os.WriteFile(path, damaged, 0600); err != nil {
					test.Fatal(err)
				}
			} else if fault == "missing registration" {
				original, _ := os.ReadFile(path)
				var record map[string]any
				_ = json.Unmarshal(original, &record)
				record["registration"] = nil
				damaged, _ = json.Marshal(record)
				if err := os.WriteFile(path, damaged, 0600); err != nil {
					test.Fatal(err)
				}
			} else if err := os.Remove(path); err != nil {
				test.Fatal(err)
			}
			if fault == "saved recovery then error" {
				configuration.Certificates[0].Env["FIXTURE_RECOVERY_MODE"] = "saved-then-fail"
			}
			if fault == "normalized key" {
				block, _ := pem.Decode(originalKey)
				privateKey, err := x509.ParsePKCS8PrivateKey(block.Bytes)
				if err != nil {
					test.Fatal(err)
				}
				encoded, err := x509.MarshalECPrivateKey(privateKey.(*ecdsa.PrivateKey))
				if err != nil {
					test.Fatal(err)
				}
				originalKey = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: encoded})
				if err := os.WriteFile(keyPath, originalKey, 0600); err != nil {
					test.Fatal(err)
				}
				configuration.Certificates[0].Env["FIXTURE_RECOVERY_MODE"] = "normalize-key"
			}
			if err := manager.New(configuration, nil).Renew(context.Background(), "example", false); err != nil {
				test.Fatal(err)
			}
			if key, _ := os.ReadFile(keyPath); !bytes.Equal(key, originalKey) {
				test.Fatal("original account key changed")
			}
			if recoveries, _ := os.ReadFile(trace + ".recoveries"); string(recoveries) != "r" {
				test.Fatalf("unexpected recovery count: %q", recoveries)
			}
			if registrations, _ := os.ReadFile(trace + ".registrations"); string(registrations) != "r" {
				test.Fatalf("replacement account registered: %q", registrations)
			}
			if calls, _ := os.ReadFile(trace); string(calls) != "xx" {
				test.Fatalf("unexpected issuance count: %q", calls)
			}
			if damaged != nil {
				backup, err := os.ReadFile(path + ".recovery")
				if err != nil || !bytes.Equal(damaged, backup) {
					test.Fatalf("damaged record evidence lost: %v", err)
				}
			}
		})
	}
}

func TestFailedAccountRecoveryPreservesNativeAndPublishedMaterial(test *testing.T) {
	for _, mode := range []string{"fail", "key-saved-then-fail", "replacement-key", "blocked-backup"} {
		test.Run(mode, func(test *testing.T) {
			configuration, trace, path, keyPath, originalKey := accountRecoverySetup(test)
			original, _ := os.ReadFile(path)
			var record map[string]any
			_ = json.Unmarshal(original, &record)
			record["registration"] = nil
			damaged, _ := json.Marshal(record)
			if err := os.WriteFile(path, damaged, 0600); err != nil {
				test.Fatal(err)
			}
			snapshotPath := filepath.Join(configuration.Storage.Path, "certificates", "example", "fullchain.pem")
			snapshot, err := os.ReadFile(snapshotPath)
			if err != nil {
				test.Fatal(err)
			}
			configuration.Certificates[0].Env["FIXTURE_RECOVERY_MODE"] = mode
			if mode == "blocked-backup" {
				if err := os.Mkdir(path+".recovery", 0700); err != nil {
					test.Fatal(err)
				}
			}
			worker := manager.New(configuration, nil)
			err = worker.Renew(context.Background(), "example", false)
			if err == nil || !strings.Contains(err.Error(), "restore") {
				test.Fatalf("recovery failure must provide safe repair guidance: %v", err)
			}
			for path, expected := range map[string][]byte{path: damaged, keyPath: originalKey, snapshotPath: snapshot} {
				actual, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(actual, expected) {
					test.Fatalf("recovery damaged %s: %v", path, err)
				}
			}
			if _, err := worker.Snapshot(context.Background(), "example"); err != nil {
				test.Fatalf("healthy matching snapshot became unavailable: %v", err)
			}
			if calls, _ := os.ReadFile(trace); string(calls) != "x" {
				test.Fatalf("failed recovery started issuance: %q", calls)
			}
		})
	}
}

func TestAccountFaultAllowsMatchingDeployment(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	accounts, err := filepath.Glob(filepath.Join(lego.NativePath(configuration.Storage.Path, configuration.Certificates[0]), "accounts", "*", "*", "account.json"))
	if err != nil || len(accounts) != 1 {
		test.Fatalf("account missing: %v %v", accounts, err)
	}
	if err := os.WriteFile(accounts[0], []byte("{broken"), 0600); err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Deploy(context.Background(), "example", false); err != nil {
		test.Fatal(err)
	}
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	if len(fixture.copies) == 0 {
		test.Fatal("matching certificate was not deployed during account fault")
	}
}

func TestRecoveryCancellationTimeoutAndProcessDeathReleaseOwnership(test *testing.T) {
	for _, interruption := range []string{"cancel", "timeout", "kill"} {
		test.Run(interruption, func(test *testing.T) {
			if interruption == "kill" && runtime.GOOS != "windows" {
				test.Skip("hard parent-death process-tree containment requires Linux runtime acceptance")
			}
			configuration, trace, path, keyPath, originalKey := accountRecoverySetup(test)
			if err := os.Remove(path); err != nil {
				test.Fatal(err)
			}
			heartbeat := trace + ".heartbeat"
			test.Setenv("FIXTURE_HEARTBEAT", heartbeat)
			test.Setenv("FIXTURE_RECOVERY_MODE", "wait")
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			done := make(chan error, 1)
			var child *exec.Cmd
			var output bytes.Buffer
			if interruption == "kill" {
				filename := filepath.Join(filepath.Dir(trace), "config.yaml")
				executable, err := os.Executable()
				if err != nil {
					test.Fatal(err)
				}
				child = exec.CommandContext(ctx, executable, "renew", "--no-deploy", "--name", "example", "--config", filename)
				child.Env = append(os.Environ(), "FIXTURE_PROCESS=cli")
				child.Stdout, child.Stderr = &output, &output
				if err := child.Start(); err != nil {
					test.Fatal(err)
				}
				go func() { done <- child.Wait() }()
			} else {
				if interruption == "timeout" {
					configuration.Scheduler.Timeout = time.Second
				}
				go func() { done <- manager.New(configuration, nil).Renew(ctx, "example", false) }()
			}
			for {
				if _, err := os.Stat(heartbeat); err == nil {
					break
				}
				select {
				case err := <-done:
					test.Fatalf("recovery exited before rendezvous: %v %s", err, output.String())
				case <-ctx.Done():
					test.Fatalf("recovery descendant did not start: %v %s", ctx.Err(), output.String())
				case <-time.After(10 * time.Millisecond):
				}
			}
			switch interruption {
			case "cancel":
				cancel()
			case "kill":
				if err := child.Process.Kill(); err != nil {
					test.Fatal(err)
				}
			}
			select {
			case err := <-done:
				if err == nil {
					test.Fatal("interruption reported success")
				}
				if interruption == "cancel" && !errors.Is(err, context.Canceled) {
					test.Fatalf("cancellation cause lost: %v", err)
				}
				if interruption == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
					test.Fatalf("timeout cause lost: %v", err)
				}
			case <-time.After(5 * time.Second):
				test.Fatal("interrupted owner did not stop")
			}
			time.Sleep(100 * time.Millisecond)
			first, _ := os.ReadFile(heartbeat)
			time.Sleep(150 * time.Millisecond)
			second, _ := os.ReadFile(heartbeat)
			if !bytes.Equal(first, second) {
				test.Fatal("recovery descendant survived owner termination")
			}
			test.Setenv("FIXTURE_RECOVERY_MODE", "")
			configuration.Scheduler.Timeout = 10 * time.Second
			retry, stopRetry := context.WithTimeout(context.Background(), 10*time.Second)
			defer stopRetry()
			if err := manager.New(configuration, nil).Renew(retry, "example", false); err != nil {
				test.Fatalf("ownership did not release for recovery retry: %v", err)
			}
			if key, _ := os.ReadFile(keyPath); !bytes.Equal(key, originalKey) {
				test.Fatal("interrupted recovery replaced original key")
			}
			for _, lock := range []string{filepath.Join(configuration.Storage.Path, "locks", "example.lock"),
				filepath.Join(configuration.Storage.Path, "locks", "accounts", filepath.Base(lego.NativePath(configuration.Storage.Path, configuration.Certificates[0]))+".lock")} {
				if _, err := os.Stat(lock); err != nil {
					test.Fatalf("persistent lock file was deleted: %v", err)
				}
			}
			if registrations, _ := os.ReadFile(trace + ".registrations"); string(registrations) != "r" {
				test.Fatalf("interruption registered replacement account: %q", registrations)
			}
		})
	}
}

func TestSharedAccountRecoverySerializesAcrossCLIProcesses(test *testing.T) {
	_, trace, path, _, _ := accountRecoverySetup(test)
	filename := filepath.Join(filepath.Dir(trace), "config.yaml")
	source, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	source = append(source, []byte("  - name: second\n    domains: [second.example.com]\n    env:\n      FIXTURE_PROCESS: lego\n      FIXTURE_TRACE: "+trace+"\n      CF_DNS_API_TOKEN: fixture-secret\n")...)
	if err := os.WriteFile(filename, source, 0600); err != nil {
		test.Fatal(err)
	}
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Issue(context.Background(), "second"); err != nil {
		test.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		test.Fatal(err)
	}
	test.Setenv("FIXTURE_RECOVERY_MODE", "rendezvous")
	release := trace + ".recovery-release"
	test.Setenv("FIXTURE_ACCOUNT_RELEASE", release)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	executable, err := os.Executable()
	if err != nil {
		test.Fatal(err)
	}
	var firstOutput, secondOutput bytes.Buffer
	start := func(name string, output *bytes.Buffer) <-chan error {
		test.Helper()
		process := exec.CommandContext(ctx, executable, "renew", "--no-deploy", "--name", name, "--config", filename)
		process.Env = append(os.Environ(), "FIXTURE_PROCESS=cli")
		if name == "second" {
			process.Env = append(process.Env, "FIXTURE_CLI_READY="+trace+".second-ready")
		}
		process.Stdout, process.Stderr = output, output
		if err := process.Start(); err != nil {
			test.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- process.Wait() }()
		return done
	}
	waitFor := func(path string) {
		test.Helper()
		for {
			if _, err := os.Stat(path); err == nil {
				return
			}
			select {
			case <-ctx.Done():
				test.Fatalf("recovery rendezvous failed: %v", ctx.Err())
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	first := start("example", &firstOutput)
	waitFor(trace + ".recovery-ready")
	second := start("second", &secondOutput)
	waitFor(trace + ".second-ready")
	select {
	case err := <-second:
		test.Fatalf("second certificate did not wait for recovery: %v %s", err, secondOutput.String())
	case <-time.After(150 * time.Millisecond):
	}
	if recoveries, _ := os.ReadFile(trace + ".recoveries"); string(recoveries) != "r" {
		test.Fatalf("recovery commands overlapped: %q", recoveries)
	}
	if err := os.WriteFile(release, []byte("release"), 0600); err != nil {
		test.Fatal(err)
	}
	if err := <-first; err != nil {
		test.Fatalf("first renewal failed: %v %s", err, firstOutput.String())
	}
	if err := <-second; err != nil {
		test.Fatalf("second renewal failed: %v %s", err, secondOutput.String())
	}
	if recoveries, _ := os.ReadFile(trace + ".recoveries"); string(recoveries) != "r" {
		test.Fatalf("second certificate repeated account recovery: %q", recoveries)
	}
	if registrations, _ := os.ReadFile(trace + ".registrations"); string(registrations) != "r" {
		test.Fatalf("recovery race registered a replacement: %q", registrations)
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "xxxx" {
		test.Fatalf("unexpected issuance count: %q", calls)
	}
}
