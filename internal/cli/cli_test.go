package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lego-manager/internal/cli"
	"lego-manager/internal/manager"
)

const source = `
version: 1
storage: {path: /yaml-data}
logging: {format: json}
defaults:
  email: admin@example.com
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
