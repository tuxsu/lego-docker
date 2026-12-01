package manager_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/cli"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func TestRenewChecksExistingWithoutChangingMaterial(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	operation := manager.New(configuration, nil)
	if err := operation.Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	before, err := operation.Snapshot(context.Background(), "example")
	if err != nil {
		test.Fatal(err)
	}
	test.Setenv("FIXTURE_MODE", "renew-skip")
	var stdout, stderr bytes.Buffer
	if code := cli.Execute(context.Background(), []string{"renew", "--name", "example", "--no-deploy", "--config", filename}, &stdout, &stderr); code != 0 {
		test.Fatalf("renew exit=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	after, err := operation.Snapshot(context.Background(), "example")
	if err != nil || before.Metadata.Fingerprint != after.Metadata.Fingerprint {
		test.Fatalf("not-due certificate changed: %v", err)
	}
	invocations, err := os.ReadFile(trace)
	if err != nil || string(invocations) != "xx" {
		test.Fatalf("renew did not check exactly once: %q %v", invocations, err)
	}
	arguments, err := os.ReadFile(trace + ".args")
	if err != nil || strings.Contains(string(arguments), "--renew-days") || strings.Contains(string(arguments), "--renew-force") ||
		strings.Contains(string(arguments), "--no-random-sleep") || strings.Contains(string(arguments), "--ari-disable") {
		test.Fatalf("official renewal defaults overridden: %s %v", arguments, err)
	}
	resource, err := os.ReadFile(filepath.Join(lego.NativePath(dataDirectory, configuration.Certificates[0]), "certificates", "example.ec256.json"))
	if err != nil || strings.Contains(string(resource), "certUrl") || strings.Contains(string(resource), "certStableUrl") {
		test.Fatalf("resource repair invented ACME URLs: %s %v", resource, err)
	}
}

func TestRenewMissingAndForceConstraintsNeverInitialize(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	for _, arguments := range [][]string{
		{"renew", "--config", filename},
		{"renew", "--force", "--config", filename},
		{"renew", "--name", "example", "--force", "--config", filename},
		{"renew", "--name", "unknown", "--config", filename},
		{"issue", "--force", "--config", filename},
	} {
		var stdout, stderr bytes.Buffer
		if code := cli.Execute(context.Background(), arguments, &stdout, &stderr); code == 0 {
			test.Fatalf("invalid request succeeded: %v", arguments)
		}
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		test.Fatal("missing certificate or rejected force reached Lego")
	}
}

func TestRenewUpdatesAndPreservesPreviousMaterialOnFailure(test *testing.T) {
	for _, mode := range []string{"", "fail-before", "fail-after"} {
		test.Run(mode, func(test *testing.T) {
			filename, dataDirectory, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			operation := manager.New(configuration, nil)
			if err := operation.Issue(context.Background(), "example"); err != nil {
				test.Fatal(err)
			}
			before, err := operation.Snapshot(context.Background(), "example")
			if err != nil {
				test.Fatal(err)
			}
			test.Setenv("FIXTURE_MODE", mode)
			test.Setenv("FIXTURE_EXPECT_FORCE", "true")
			configuration.Certificates[0].RenewDays = 17
			operation = manager.New(configuration, nil)
			if err := operation.Renew(context.Background(), "", true); err == nil {
				test.Fatal("Manager accepted unnamed force")
			}
			err = operation.Renew(context.Background(), "example", true)
			if (err != nil) != (mode == "fail-before") {
				test.Fatalf("unexpected renewal result: %v", err)
			}
			after, err := operation.Snapshot(context.Background(), "example")
			if err != nil {
				test.Fatal(err)
			}
			unchanged := before.Metadata.Fingerprint == after.Metadata.Fingerprint
			if unchanged != (mode == "fail-before") {
				test.Fatal("final material does not match renewal outcome")
			}
			invocations, err := os.ReadFile(trace)
			if err != nil || string(invocations) != "xx" {
				test.Fatalf("renew invoked more than once: %q %v", invocations, err)
			}
			arguments, err := os.ReadFile(trace + ".args")
			if err != nil || !strings.Contains(string(arguments), "--renew-days\n17") || !strings.Contains(string(arguments), "--renew-force") {
				test.Fatalf("explicit renewal options missing: %s %v", arguments, err)
			}
			if mode == "fail-after" {
				test.Setenv("FIXTURE_MODE", "fail-before")
				if err := operation.Issue(context.Background(), "example"); err != nil {
					test.Fatal(err)
				}
				invocations, _ := os.ReadFile(trace)
				if string(invocations) != "xx" {
					test.Fatal("saved certificate was reissued after Hook failure")
				}
			}
			published, err := os.ReadFile(filepath.Join(dataDirectory, "certificates", "example", "cert.pem"))
			if err != nil || !bytes.Equal(published, after.Files["cert.pem"]) {
				test.Fatal("standard outputs do not match returned snapshot")
			}
		})
	}
}

func TestRenewAndIssueApplyConfigurationDrift(test *testing.T) {
	for _, operationName := range []string{"issue", "renew"} {
		for _, drift := range []string{"remove-san", "key-type", "server"} {
			test.Run(operationName+"/"+drift, func(test *testing.T) {
				filename, dataDirectory, trace := fixtureConfig(test)
				configuration, err := config.Load(filename, config.Overrides{})
				if err != nil {
					test.Fatal(err)
				}
				operation := manager.New(configuration, nil)
				if err := operation.Issue(context.Background(), "example"); err != nil {
					test.Fatal(err)
				}
				before, err := operation.Snapshot(context.Background(), "example")
				if err != nil {
					test.Fatal(err)
				}
				switch drift {
				case "remove-san":
					configuration.Certificates[0].Domains = []string{"example.com"}
				case "key-type":
					configuration.Certificates[0].KeyType = "ec384"
				case "server":
					reloadFixtureServer(test, filename, configuration, "https://other.example/directory")
				}
				test.Setenv("FIXTURE_MODE", "fail-before")
				operation = manager.New(configuration, nil)
				if operationName == "issue" {
					err = operation.Issue(context.Background(), "example")
				} else {
					err = operation.Renew(context.Background(), "example", false)
				}
				if err == nil {
					test.Fatal("failed drift check succeeded")
				}
				published, err := os.ReadFile(filepath.Join(dataDirectory, "certificates", "example", "cert.pem"))
				if err != nil || !bytes.Equal(published, before.Files["cert.pem"]) {
					test.Fatal("failed drift deleted or replaced previous valid snapshot")
				}
				test.Setenv("FIXTURE_MODE", "")
				if operationName == "issue" {
					err = operation.Issue(context.Background(), "example")
				} else {
					err = operation.Renew(context.Background(), "example", false)
				}
				if operationName == "renew" && drift == "server" {
					if err == nil {
						test.Fatal("renew initialized a different ACME server")
					}
					invocations, _ := os.ReadFile(trace)
					if string(invocations) != "x" {
						test.Fatal("other-server renewal reached Lego")
					}
					return
				}
				if err != nil {
					test.Fatal(err)
				}
				snapshot, err := operation.Snapshot(context.Background(), "example")
				policy := configuration.Certificates[0]
				if err != nil || snapshot.Metadata.KeyType != policy.KeyType || snapshot.Metadata.Server != policy.Server ||
					strings.Join(snapshot.Metadata.Domains, ",") != strings.Join(policy.Domains, ",") && drift == "remove-san" {
					test.Fatalf("configuration drift not applied: %+v %v", snapshot, err)
				}
				arguments, _ := os.ReadFile(trace + ".args")
				if !strings.Contains(string(arguments), "--force-cert-domains") || strings.Contains(string(arguments), "--renew-force") {
					test.Fatal("configuration reconciliation must enforce exact SANs without implicit force")
				}
			})
		}
	}
}

func TestMalformedOrFutureNativeResourceRefusesRenewal(test *testing.T) {
	for _, resource := range []string{`{broken`, `{"schema_version":2}`, `{"id":"other","domains":["example.com"],"keyType":"EC256"}`} {
		test.Run(resource, func(test *testing.T) {
			filename, dataDirectory, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			operation := manager.New(configuration, nil)
			if err := operation.Issue(context.Background(), "example"); err != nil {
				test.Fatal(err)
			}
			path := filepath.Join(lego.NativePath(dataDirectory, configuration.Certificates[0]), "certificates", "example.ec256.json")
			if err := os.WriteFile(path, []byte(resource), 0600); err != nil {
				test.Fatal(err)
			}
			if err := operation.Renew(context.Background(), "example", false); err == nil {
				test.Fatal("invalid resource accepted")
			}
			after, _ := os.ReadFile(path)
			invocations, _ := os.ReadFile(trace)
			if string(after) != resource || string(invocations) != "x" {
				test.Fatal("invalid resource changed or triggered Lego")
			}
		})
	}
}

func TestRenewAcceptsAndPreservesOfficialResource(test *testing.T) {
	filename, dataDirectory, _ := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	operation := manager.New(configuration, nil)
	if err := operation.Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	path := filepath.Join(lego.NativePath(dataDirectory, configuration.Certificates[0]), "certificates", "example.ec256.json")
	resource := []byte(`{"id":"example.ec256","domains":["example.com","*.example.com"],"keyType":"EC256","certUrl":"https://ca.example/cert/1","certStableUrl":"","origin":"command"}`)
	if err := os.WriteFile(path, resource, 0600); err != nil {
		test.Fatal(err)
	}
	test.Setenv("FIXTURE_MODE", "renew-skip")
	if err := operation.Renew(context.Background(), "example", false); err != nil {
		test.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(resource, after) {
		test.Fatalf("existing resource was rewritten: %s %v", after, err)
	}
}

func TestStatusReportsActualMaterialsWithoutACME(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	operation := manager.New(configuration, nil)
	if err := operation.Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	snapshot, err := operation.Snapshot(context.Background(), "example")
	if err != nil {
		test.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := cli.Execute(context.Background(), []string{"status", "--name", "example", "--output", "json", "--config", filename}, &stdout, &stderr); code != 0 {
		test.Fatalf("status failed: %s %s", stdout.String(), stderr.String())
	}
	var statuses []struct {
		Name        string    `json:"name"`
		Domains     []string  `json:"domains"`
		Fingerprint string    `json:"fingerprint"`
		NotBefore   time.Time `json:"not_before"`
		NotAfter    time.Time `json:"not_after"`
		State       string    `json:"state"`
		Deployment  struct {
			State string `json:"state"`
		} `json:"deployment"`
		Schedule struct {
			State string `json:"state"`
		} `json:"schedule"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &statuses); err != nil || len(statuses) != 1 {
		test.Fatalf("status is not clean JSON: %s %v", stdout.String(), err)
	}
	actual := statuses[0]
	if actual.Name != "example" || len(actual.Domains) != 2 || actual.Fingerprint != snapshot.Metadata.Fingerprint ||
		actual.NotBefore.IsZero() || actual.NotAfter.IsZero() || actual.State != "available" ||
		actual.Deployment.State != "not_configured" || actual.Schedule.State != "scheduled" {
		test.Fatalf("inaccurate status: %+v", actual)
	}
	invocations, _ := os.ReadFile(trace)
	if string(invocations) != "x" {
		test.Fatal("status called Lego")
	}
}

func TestFutureSchemaWithIncompatibleFieldsIsPreserved(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	operation := manager.New(configuration, nil)
	if err := operation.Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	snapshot, err := operation.Snapshot(context.Background(), "example")
	if err != nil {
		test.Fatal(err)
	}
	path := filepath.Join(dataDirectory, "state", "example", "certificate.json")
	future := []byte(`{"schema_version":3,"domains":{"new":"format"},"files":false}`)
	if err := os.WriteFile(path, future, 0600); err != nil {
		test.Fatal(err)
	}
	for _, check := range []func() error{
		func() error { return operation.Issue(context.Background(), "example") },
		func() error { return operation.Renew(context.Background(), "example", false) },
		func() error {
			_, err := operation.Status(context.Background(), "example")
			return err
		},
		func() error {
			_, err := operation.Snapshot(context.Background(), "example")
			return err
		},
		func() error {
			return certificate.NewStore(dataDirectory, configuration.Certificates[0]).Publish(snapshot, time.Now())
		},
	} {
		if err := check(); !errors.Is(err, certificate.ErrSchema) {
			test.Fatalf("unsupported schema accepted: %v", err)
		}
		actual, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(actual, future) {
			test.Fatalf("future state overwritten: %s, %v", actual, err)
		}
	}
	invocations, err := os.ReadFile(trace)
	if err != nil || string(invocations) != "x" {
		test.Fatalf("schema failure invoked Lego: %q %v", invocations, err)
	}
}

func TestExpiredMaterialCanBeInspectedAndRenewed(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	policy := configuration.Certificates[0]
	if err := lego.Run(context.Background(), configuration.Lego.Binary, dataDirectory, policy, zap.NewNop()); err != nil {
		test.Fatal(err)
	}
	directory := filepath.Join(lego.NativePath(dataDirectory, policy), "certificates")
	if err := os.MkdirAll(directory, 0700); err != nil {
		test.Fatal(err)
	}
	certificatePEM, issuerPEM, privatePEM, err := materialFor(policy.Domains, policy.KeyType, func(leaf *x509.Certificate) {
		leaf.NotBefore = time.Now().Add(-30 * time.Minute)
		leaf.NotAfter = time.Now().Add(-time.Minute)
	})
	if err != nil {
		test.Fatal(err)
	}
	for suffix, data := range map[string][]byte{".crt": append(certificatePEM, issuerPEM...), ".issuer.crt": issuerPEM, ".key": privatePEM} {
		if err := os.WriteFile(filepath.Join(directory, certificate.NativeName(policy.Name, policy.KeyType)+suffix), data, 0600); err != nil {
			test.Fatal(err)
		}
	}
	operation := manager.New(configuration, nil)
	statuses, err := operation.Status(context.Background(), "example")
	if err != nil || len(statuses) != 1 || statuses[0].State != "expired" || statuses[0].Fingerprint == "" {
		test.Fatalf("expired material not inspectable: %+v %v", statuses, err)
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "x" {
		test.Fatal("inspection invoked Lego")
	}
	if _, err := operation.Snapshot(context.Background(), "example"); err == nil {
		test.Fatal("inspection made expired material deployable")
	}
	if err := operation.Renew(context.Background(), "example", false); err != nil {
		test.Fatal(err)
	}
	if _, err := operation.Snapshot(context.Background(), "example"); err != nil {
		test.Fatalf("renew did not publish valid material: %v", err)
	}
}

func TestRenewRefusesCorruptNativeDespiteValidPublishedSnapshot(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	operation := manager.New(configuration, nil)
	if err := operation.Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	path := filepath.Join(lego.NativePath(dataDirectory, configuration.Certificates[0]), "certificates", "example.ec256.key")
	if err := os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
		test.Fatal(err)
	}
	if err := operation.Renew(context.Background(), "example", false); err == nil {
		test.Fatal("corrupt native material reached renewal")
	}
	invocations, _ := os.ReadFile(trace)
	if string(invocations) != "x" {
		test.Fatal("corrupt native material invoked Lego")
	}
}

func TestKeyTypeChangeDoesNotInitializeOverPartialNativeData(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	operation := manager.New(configuration, nil)
	if err := operation.Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].KeyType = "ec384"
	operation = manager.New(configuration, nil)
	directory := filepath.Join(lego.NativePath(dataDirectory, configuration.Certificates[0]), "certificates")
	if err := os.MkdirAll(directory, 0700); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "example.ec384.key"), []byte("partial"), 0600); err != nil {
		test.Fatal(err)
	}
	if err := operation.Renew(context.Background(), "example", false); err == nil {
		test.Fatal("key type change initialized over partial native data")
	}
	invocations, _ := os.ReadFile(trace)
	if string(invocations) != "x" {
		test.Fatal("partial native data reached Lego")
	}
}

func TestRenewPublicationFailureDoesNotCallACME(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	operation := manager.New(configuration, nil)
	if err := operation.Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	path := filepath.Join(dataDirectory, "certificates", "example", "fullchain.pem")
	if err := os.Remove(path); err != nil {
		test.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		test.Fatal(err)
	}
	if err := operation.Renew(context.Background(), "example", false); err == nil {
		test.Fatal("publication failure accepted")
	}
	invocations, _ := os.ReadFile(trace)
	if string(invocations) != "x" {
		test.Fatal("export failure triggered another ACME operation")
	}
}

func TestStatusMissingSelectionTextAndDrift(test *testing.T) {
	filename, _, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	operation := manager.New(configuration, nil)
	statuses, err := operation.Status(context.Background(), "")
	if err != nil || len(statuses) != 1 || statuses[0].State != "missing" || statuses[0].Fingerprint != "" {
		test.Fatalf("missing material reported inaccurately: %+v %v", statuses, err)
	}
	if _, err := operation.Status(context.Background(), "unknown"); err == nil {
		test.Fatal("unknown name accepted")
	}
	var stdout, stderr bytes.Buffer
	if code := cli.Execute(context.Background(), []string{"status", "--output", "xml", "--config", filename}, &stdout, &stderr); code == 0 ||
		stdout.Len() != 0 || !strings.Contains(stderr.String(), "status output must be text or json") {
		test.Fatalf("invalid output choice was not rejected explicitly: %s %s", stdout.String(), stderr.String())
	}
	if err := operation.Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := cli.Execute(context.Background(), []string{"status", "--output", "text", "--config", filename}, &stdout, &stderr); code != 0 ||
		!strings.Contains(stdout.String(), "example: available") || !strings.Contains(stdout.String(), "fingerprint:") ||
		!strings.Contains(stdout.String(), "schedule: scheduled") || !strings.Contains(stdout.String(), "next_check:") {
		test.Fatalf("text status incomplete: %s %s", stdout.String(), stderr.String())
	}
	configuration.Certificates[0].Domains = []string{"example.com"}
	reloadFixtureServer(test, filename, configuration, "https://new.example/directory")
	operation = manager.New(configuration, nil)
	statuses, err = operation.Status(context.Background(), "example")
	if err != nil || len(statuses) != 1 || statuses[0].MatchesConfiguration || statuses[0].State != "configuration_mismatch" ||
		len(statuses[0].Domains) != 2 || statuses[0].Server == configuration.Certificates[0].Server {
		test.Fatalf("status concealed actual material after drift: %+v %v", statuses, err)
	}
	invocations, _ := os.ReadFile(trace)
	if string(invocations) != "x" {
		test.Fatal("status called Lego")
	}
}

func TestNamedCLIForceAndStatusDoNotAccessDocker(test *testing.T) {
	filename, _, _ := fixtureConfig(test)
	data, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	data = bytes.Replace(data, []byte("docker: {enabled: false}"), []byte("docker: {enabled: true, host: 'unix:///no-docker.sock'}"), 1)
	if err := os.WriteFile(filename, data, 0600); err != nil {
		test.Fatal(err)
	}
	test.Setenv("FIXTURE_EXPECT_FORCE", "true")
	for _, arguments := range [][]string{
		{"issue", "--no-deploy", "--config", filename},
		{"renew", "--name", "example", "--force", "--no-deploy", "--config", filename},
		{"status", "--name", "example", "--output", "json", "--config", filename},
	} {
		var stdout, stderr bytes.Buffer
		if code := cli.Execute(context.Background(), arguments, &stdout, &stderr); code != 0 {
			test.Fatalf("operation failed without Docker: %v %s %s", arguments, stdout.String(), stderr.String())
		}
	}
}
