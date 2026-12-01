package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tuxsu/lego-docker/internal/cli"
	"github.com/tuxsu/lego-docker/internal/manager"
)

const source = `
version: 1
storage: {path: /yaml-data}
logging: {format: json}
defaults:
  cas:
    - {name: primary, email: admin@example.com, server: 'https://ca.example/directory'}
  dns: cloudflare
certificates:
  - name: example
    domains: [example.com]
    env: {CF_DNS_API_TOKEN: '${CLI_TEST_TOKEN}'}
`

func TestValidateReportsEffectiveSettingsWithoutSideEffects(t *testing.T) {
	for _, name := range []string{"TZ", "LOG_LEVEL", "LOG_FORMAT", "DOCKER_HOST"} {
		t.Setenv(name, "")
	}
	directory := t.TempDir()
	filename := filepath.Join(directory, "config.yaml")
	if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", filename)
	t.Setenv("DATA_DIR", "/environment-data")
	t.Setenv("CLI_TEST_TOKEN", "cli-secret-must-not-appear")
	var stdout, stderr bytes.Buffer
	dataDirectory := filepath.Join(directory, "untouched-data")
	code := cli.Execute(context.Background(), []string{"validate", "--data-dir", dataDirectory, "--log-level", "debug"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr.String())
	}
	var entry map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["data_dir"] != dataDirectory || entry["log_level"] != "debug" || entry["certificates"] != float64(1) {
		t.Fatalf("effective settings not reported: %v", entry)
	}
	if _, err := os.Stat(dataDirectory); !os.IsNotExist(err) {
		t.Fatal("validation modified the data directory")
	}
	if strings.Contains(stdout.String()+stderr.String(), "cli-secret-must-not-appear") {
		t.Fatal("validation leaked credentials")
	}
	t.Setenv("CONFIG_FILE", filepath.Join(directory, "missing-config"))
	stdout.Reset()
	stderr.Reset()
	if code := cli.Execute(context.Background(), []string{"--config", filename, "validate"}, &stdout, &stderr); code != 0 {
		t.Fatalf("explicit config did not override environment: %s", stderr.String())
	}
}

func TestHelpAndVersionDoNotRequireConfiguration(t *testing.T) {
	t.Setenv("CONFIG_FILE", filepath.Join(t.TempDir(), "missing"))
	for _, arguments := range [][]string{{"version"}, {"help"}, {"--help"}, {"validate", "--help"}} {
		var stdout, stderr bytes.Buffer
		if code := cli.Execute(context.Background(), arguments, &stdout, &stderr); code != 0 || stdout.Len() == 0 {
			t.Fatalf("args=%q exit=%d stdout=%s stderr=%s", arguments, code, stdout.String(), stderr.String())
		}
	}
}

func TestPublishedCAExamplesValidateWithoutSideEffects(test *testing.T) {
	for _, name := range []string{"CONFIG_FILE", "DATA_DIR", "TZ", "LOG_LEVEL", "LOG_FORMAT", "DOCKER_HOST"} {
		test.Setenv(name, "")
	}
	hmacPath := filepath.Join(test.TempDir(), "eab-hmac")
	if err := os.WriteFile(hmacPath, []byte("ZXhhbXBsZS1vbmx5\n"), 0600); err != nil {
		test.Fatal(err)
	}
	for name, value := range map[string]string{
		"CF_TOKEN_COM": "example-com-secret", "CF_TOKEN_NET": "example-net-secret",
		"EAB_DIRECTORY": "http://127.0.0.1:1/not-contacted/directory",
		"EAB_EMAIL":     "operator@example.com", "EAB_KID": "example-eab-kid", "EAB_HMAC_FILE": hmacPath,
	} {
		test.Setenv(name, value)
	}
	for _, filename := range []string{"config.example.yaml", "examples/config.yaml", "examples/eab.yaml"} {
		test.Run(filename, func(test *testing.T) {
			directory := filepath.Join(test.TempDir(), "untouched")
			var stdout, stderr bytes.Buffer
			code := cli.Execute(context.Background(), []string{
				"--config", filepath.Join("..", "..", filename), "--data-dir", directory, "validate",
			}, &stdout, &stderr)
			if code != 0 {
				test.Fatalf("published example validation: %d %s", code, stderr.String())
			}
			if _, err := os.Stat(directory); !os.IsNotExist(err) {
				test.Fatalf("validation touched data directory: %v", err)
			}
			for _, secret := range []string{"example-com-secret", "example-net-secret", "example-eab-kid", "ZXhhbXBsZS1vbmx5"} {
				if strings.Contains(stdout.String()+stderr.String(), secret) {
					test.Fatal("example validation exposed credentials")
				}
			}
		})
	}
}

func TestInvalidConfigurationExitsNonzeroWithoutSensitiveErrors(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("CLI_TEST_TOKEN", "cli-secret-must-not-appear")
	malformed := strings.Replace(source, "dns: cloudflare", "dns: {provider: cli-secret-must-not-appear}", 1)
	if err := os.WriteFile(filename, []byte(malformed), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := cli.Execute(context.Background(), []string{"validate", "--config", filename}, &stdout, &stderr); code == 0 {
		t.Fatal("invalid configuration exited successfully")
	}
	if stderr.Len() == 0 || strings.Contains(stdout.String()+stderr.String(), "cli-secret-must-not-appear") {
		t.Fatal("invalid configuration did not produce a safe error")
	}
}

func TestExplicitEmptyFlagCannotFallBackToEnvironment(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_FILE", filename)
	t.Setenv("CLI_TEST_TOKEN", "fixture-token")
	for _, flag := range []string{"--config", "--data-dir", "--log-level", "--log-format"} {
		var stdout, stderr bytes.Buffer
		if code := cli.Execute(context.Background(), []string{"validate", flag, ""}, &stdout, &stderr); code == 0 {
			t.Fatalf("explicit empty %s was ignored", flag)
		}
	}
}

func TestPermanentConfigurationFailureExits78(test *testing.T) {
	for _, operation := range []string{"daemon", "once", "validate", "status"} {
		var stdout, stderr bytes.Buffer
		code := cli.Execute(context.Background(), []string{operation, "--config", filepath.Join(test.TempDir(), "missing")}, &stdout, &stderr)
		if code != 78 || stderr.Len() == 0 {
			test.Fatalf("%s: exit=%d diagnostics=%q", operation, code, stderr.String())
		}
	}
}

func TestPermanentSchedulerFailurePreservesSafeClassification(test *testing.T) {
	test.Setenv("CLI_TEST_TOKEN", "cli-secret-must-not-appear")
	for _, content := range []string{`{"schema_version":99,"last_check":{"future":true}}`, `{"schema_version":1,`, `{"schema_version":1,"certificate_retry":{"attempts":0}}`} {
		test.Run(content, func(test *testing.T) {
			directory := test.TempDir()
			filename := filepath.Join(directory, "config.yaml")
			if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
				test.Fatal(err)
			}
			path := filepath.Join(directory, "state", "example", "scheduler.json")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				test.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				test.Fatal(err)
			}
			arguments := []string{"daemon", "--config", filename, "--data-dir", directory, "--no-deploy"}
			var stdout, stderr bytes.Buffer
			command := cli.NewCommand()
			command.SetArgs(arguments)
			command.SetOut(&stdout)
			command.SetErr(&stderr)
			err := command.ExecuteContext(context.Background())
			if !errors.Is(err, manager.ErrPermanent) || err.Error() != "daemon failed" {
				test.Fatalf("safe error lost classification: %v", err)
			}
			if code := cli.Execute(context.Background(), arguments, &stdout, &stderr); code != 78 {
				test.Fatalf("permanent startup failure: exit=%d stderr=%s", code, stderr.String())
			}
			data, _ := os.ReadFile(path)
			if string(data) != content || strings.Contains(stdout.String()+stderr.String(), "cli-secret-must-not-appear") {
				test.Fatal("startup changed state or exposed credentials")
			}
		})
	}
}

func TestValidateNamedCAsIsReadOnlyAndRejectsUnsafeConfigurations(t *testing.T) {
	for _, name := range []string{"TZ", "LOG_LEVEL", "LOG_FORMAT", "DOCKER_HOST", "DOCKER_CERT_PATH", "DOCKER_TLS_VERIFY", "DATA_DIR"} {
		t.Setenv(name, "")
	}
	t.Setenv("CLI_TEST_TOKEN", "cli-secret-must-not-appear")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		writer.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	directory := t.TempDir()
	dataDirectory := filepath.Join(directory, "data")
	if err := os.Mkdir(dataDirectory, 0700); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(dataDirectory, "managed-state")
	if err := os.WriteFile(statePath, []byte("preserve existing managed data"), 0600); err != nil {
		t.Fatal(err)
	}
	multiple := strings.Replace(source,
		"- {name: primary, email: admin@example.com, server: 'https://ca.example/directory'}",
		"- {name: primary, email: admin@example.com, server: '"+server.URL+"/first/directory'}\n"+
			"    - {name: alternate, email: alternate@example.com, server: '"+server.URL+"/second/directory', eab: {enabled: false}}", 1)
	multiple = strings.Replace(multiple, "domains: [example.com]", "domains: [example.com, '*.example.com']\n    ca: alternate", 1)
	multiple += "  - name: implicit\n    domains: [other.example.com]\n"
	multiple += "docker: {host: '" + strings.Replace(server.URL, "http://", "tcp://", 1) + "'}\n"
	multiple += "lego: {binary: missing-lego-must-not-execute}\n"
	cases := []struct {
		name   string
		source string
		code   int
	}{
		{"valid", multiple, 0},
		{"unknown CA", strings.Replace(multiple, "ca: alternate", "ca: absent", 1), 78},
		{"enabled EAB", strings.Replace(multiple, "enabled: false", "enabled: true, kid: cli-secret-must-not-appear, hmac: c2VjcmV0", 1), 0},
		{"invalid EAB", strings.Replace(multiple, "enabled: false", "enabled: true, kid: cli-secret-must-not-appear, hmac: '!invalid/'", 1), 78},
		{"legacy field", strings.Replace(multiple, "    ca: alternate", "    ca: alternate\n    email: cli-secret-must-not-appear", 1), 78},
	}
	for _, entry := range cases {
		t.Run(entry.name, func(t *testing.T) {
			filename := filepath.Join(directory, "config.yaml")
			if err := os.WriteFile(filename, []byte(entry.source), 0600); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			code := cli.Execute(context.Background(), []string{"validate", "--config", filename, "--data-dir", dataDirectory}, &stdout, &stderr)
			if code != entry.code || strings.Contains(stdout.String()+stderr.String(), "cli-secret-must-not-appear") {
				t.Fatalf("unexpected or unsafe validation result: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
			}
			if entry.code == 0 && !strings.Contains(stdout.String(), `"certificates":2`) {
				t.Fatal("validation did not report the complete certificate configuration")
			}
			data, err := os.ReadFile(statePath)
			if err != nil || string(data) != "preserve existing managed data" {
				t.Fatal("validation modified existing managed data")
			}
			files, err := os.ReadDir(dataDirectory)
			if err != nil || len(files) != 1 || requests.Load() != 0 {
				t.Fatal("validation wrote managed files or contacted CA/Docker")
			}
		})
	}
}
