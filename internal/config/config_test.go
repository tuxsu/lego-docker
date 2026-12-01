package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tuxsu/lego-docker/internal/config"
)

const validConfig = `
defaults:
  cas:
    - name: primary
      email: admin@example.com
      server: https://acme-v02.api.letsencrypt.org/directory
  dns: cloudflare
  env: {CF_DNS_API_TOKEN: fixture-token}
certificates:
  - name: primary
    domains: [example.com]
`

func cleanEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{"CONFIG_FILE", "DATA_DIR", "LOG_LEVEL", "LOG_FORMAT", "TZ", "DOCKER_HOST", "DOCKER_CERT_PATH", "DOCKER_TLS_VERIFY"} {
		t.Setenv(name, "")
	}
}

func writeConfig(t *testing.T, source string) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return filename
}

func TestLoadEffectiveConfiguration(t *testing.T) {
	cleanEnvironment(t)
	t.Setenv("TZ", "UTC")
	t.Setenv("DATA_DIR", "/environment")
	t.Setenv("LOG_LEVEL", "warn")
	t.Setenv("LOG_FORMAT", "json")
	t.Setenv("DOCKER_HOST", "unix:///environment.sock")
	t.Setenv("DNS_TOKEN", "sensitive-value")
	filename := writeConfig(t, `
storage:
  path: /yaml
defaults:
  cas:
    - name: primary
      email: admin@example.com
      server: https://acme-v02.api.letsencrypt.org/directory
  dns: cloudflare
  env:
    CF_DNS_API_TOKEN: ${DNS_TOKEN}
certificates:
  - name: primary
    domains: [example.com, "*.example.com"]
  - name: secondary
    domains: [other.example.com]
    key_type: rsa4096
    renew_days: 20
`)
	loaded, err := config.Load(filename, config.Overrides{DataDir: "/cli", LogLevel: "debug"})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Storage.Path != "/cli" || loaded.Logging.Level != "debug" || loaded.Logging.Format != "json" {
		t.Fatalf("overrides not applied: path=%s level=%s format=%s", loaded.Storage.Path, loaded.Logging.Level, loaded.Logging.Format)
	}
	if loaded.Docker.Host != "unix:///environment.sock" || loaded.Timezone != "UTC" {
		t.Fatal("environment defaults not applied")
	}
	primary := loaded.Certificates[0]
	if primary.Email != "admin@example.com" || primary.DNS != "cloudflare" || primary.Env["CF_DNS_API_TOKEN"] != "sensitive-value" {
		t.Fatal("certificate did not inherit resolved defaults")
	}
	if primary.KeyType != "ec256" || primary.RenewDays != 0 || primary.Cron != "0 0 * * *" || primary.Server != "https://acme-v02.api.letsencrypt.org/directory" {
		t.Fatal("effective certificate defaults not applied")
	}
	if loaded.Certificates[1].KeyType != "rsa4096" || loaded.Certificates[1].RenewDays != 20 || loaded.Scheduler.Timeout != 10*time.Minute {
		t.Fatal("certificate overrides or scheduler defaults not applied")
	}
	if len(loaded.Secrets()) != 1 || loaded.Secrets()[0] != "sensitive-value" {
		t.Fatal("credential inventory missing")
	}
}

func TestLoadRejectsInvalidConfigurationWithoutSecrets(t *testing.T) {
	cases := map[string]string{
		"unknown field":          validConfig + "surprise: fixture-token\n",
		"duplicate name":         validConfig + "  - name: primary\n    domains: [other.example.com]\n",
		"unsafe name":            strings.Replace(validConfig, "name: primary", "name: ../escape", 1),
		"missing email":          strings.Replace(validConfig, "email: admin@example.com", "email: ''", 1),
		"missing provider":       strings.Replace(validConfig, "dns: cloudflare", "dns: ''", 1),
		"invalid server":         strings.Replace(validConfig, "https://acme-v02.api.letsencrypt.org/directory", "http://remote.example/directory", 1),
		"credentials in server":  strings.Replace(validConfig, "https://acme-v02.api.letsencrypt.org/directory", "https://user:fixture-token@example.com/directory", 1),
		"invalid cron":           "scheduler: {cron: '@every 1h'}\n" + validConfig,
		"seconds cron":           "scheduler: {cron: '0 0 0 * * *'}\n" + validConfig,
		"timezone":               "timezone: Unknown/Secret\n" + validConfig,
		"negative renewal":       strings.Replace(validConfig, "dns: cloudflare", "dns: cloudflare\n  renew_days: -1", 1),
		"bad default overridden": strings.Replace(validConfig, "dns: cloudflare", "dns: cloudflare\n  key_type: invalid", 1) + "    key_type: ec256\n",
		"invalid domain":         strings.Replace(validConfig, "example.com]", "https://example.com]", 1),
		"duplicate domain":       strings.Replace(validConfig, "[example.com]", "[example.com, example.com]", 1),
		"missing environment":    strings.Replace(validConfig, "fixture-token", "${MISSING_CONFIG_TEST_CREDENTIAL}", 1),
		"relative data path":     "storage: {path: ../relative}\n" + validConfig,
		"path traversal":         "storage: {path: /data/../escape}\n" + validConfig,
		"invalid log level":      "logging: {level: verbose}\n" + validConfig,
		"invalid log format":     "logging: {format: xml}\n" + validConfig,
		"invalid log color":      "logging: {color: rainbow}\n" + validConfig,
		"invalid stacktrace":     "logging: {stacktrace: invalid}\n" + validConfig,
		"unbounded concurrency":  "scheduler: {concurrency: 0}\n" + validConfig,
		"negative timeout":       "scheduler: {timeout: -1s}\n" + validConfig,
		"invalid backoff":        "scheduler: {retry: {initial_interval: 2h, max_interval: 1h}}\n" + validConfig,
		"invalid jitter":         "scheduler: {retry: {jitter: 2}}\n" + validConfig,
		"unsafe remote docker":   "docker: {host: 'tcp://docker.example.com:2375'}\n" + validConfig,
		"no certificates":        strings.Split(validConfig, "certificates:")[0],
		"multiple documents":     validConfig + "\n---\ncertificates: []\n",
		"duplicate yaml key":     validConfig + "certificates: []\n",
		"null policy":            strings.Replace(validConfig, "email: admin@example.com", "email: null", 1),
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			cleanEnvironment(t)
			configuration, err := config.Load(writeConfig(t, source), config.Overrides{})
			if err == nil {
				t.Fatal("invalid configuration accepted")
			}
			if configuration != nil || strings.Contains(err.Error(), "fixture-token") {
				t.Fatal("invalid configuration or credentials escaped")
			}
		})
	}
}

func TestDeploymentSafetyAndPotentialLabelOverlap(t *testing.T) {
	base := validConfig + `    deploy:
      - labels: {app: nginx}
        files:
          fullchain: {path: /etc/tls/site.crt, mode: "0644", uid: 33, gid: 44}
          key: {path: /etc/tls/site.key}
        commands: [[nginx, -t], [nginx, -s, reload]]
        exec_user: "33:44"
`
	overlap := `      - labels: {role: web}
        files:
          key: {path: /etc/tls/site.crt}
`
	for _, test := range []struct {
		name   string
		source string
		valid  bool
	}{
		{"valid", base, true},
		{"potential overlap despite different labels", base + overlap, false},
		{"mutually exclusive labels", base + strings.Replace(overlap, "role: web", "app: haproxy", 1), true},
		{"ancestor collision", base + strings.Replace(overlap, "/etc/tls/site.crt", "/etc/tls", 1), false},
		{"duplicate within target", strings.Replace(base, "/etc/tls/site.key", "/etc/tls/site.crt", 1), false},
		{"file directory within target", strings.Replace(base, "/etc/tls/site.key", "/etc/tls/site.crt/key.pem", 1), false},
		{"relative destination", strings.Replace(base, "/etc/tls/site.crt", "site.crt", 1), false},
		{"traversal destination", strings.Replace(base, "/etc/tls/site.crt", "/etc/tls/../site.crt", 1), false},
		{"windows destination", strings.Replace(base, "/etc/tls/site.crt", `C:\tls\site.crt`, 1), false},
		{"special mode", strings.Replace(base, `"0644"`, `"4644"`, 1), false},
		{"negative uid", strings.Replace(base, "uid: 33", "uid: -1", 1), false},
		{"overflow gid", strings.Replace(base, "gid: 44", "gid: 4294967296", 1), false},
		{"unknown file", strings.Replace(base, "fullchain:", "unknown:", 1), false},
		{"empty argv", strings.Replace(base, "[nginx, -t]", "[]", 1), false},
		{"empty executable", strings.Replace(base, "[nginx, -t]", "['', -t]", 1), false},
		{"empty selector", strings.Replace(base, "{app: nginx}", "{}", 1), false},
		{"no files", strings.Replace(base, "files:", "files: {}\n        unused:", 1), false},
		{"invalid exec user", strings.Replace(base, `"33:44"`, `"-1:44"`, 1), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			cleanEnvironment(t)
			loaded, err := config.Load(writeConfig(t, test.source), config.Overrides{})
			if (err == nil) != test.valid {
				t.Fatalf("valid=%v, err=%v", test.valid, err)
			}
			if test.valid && loaded.Certificates[0].Deploy[0].Files["key"].Mode != 0600 {
				t.Fatal("private key default mode must be 0600")
			}
		})
	}
	t.Run("cross certificate conflicts", func(t *testing.T) {
		cleanEnvironment(t)
		source := base + `  - name: second
    domains: [other.example.com]
    deploy:
      - labels: {role: web}
        files: {cert: {path: /etc/tls/site.crt}}
`
		if _, err := config.Load(writeConfig(t, source), config.Overrides{}); err == nil {
			t.Fatal("cross-certificate overlap accepted")
		}
	})
}

func TestFileCredentialsAreBoundedAndInventoriedWithoutReplacingPaths(t *testing.T) {
	cleanEnvironment(t)
	secretFile := filepath.Join(t.TempDir(), "credential")
	if err := os.WriteFile(secretFile, []byte("file-secret-value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIAL_PATH", secretFile)
	source := strings.Replace(validConfig, "CF_DNS_API_TOKEN: fixture-token", "CF_DNS_API_TOKEN_FILE: '${CREDENTIAL_PATH}'", 1)
	loaded, err := config.Load(writeConfig(t, source), config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Certificates[0].Env["CF_DNS_API_TOKEN_FILE"] != secretFile {
		t.Fatal("official provider file environment must retain its path")
	}
	if !strings.Contains(strings.Join(loaded.Secrets(), ","), "file-secret-value") {
		t.Fatal("file credential not inventoried for redaction")
	}
	for _, contents := range []string{"", strings.Repeat("x", (64<<10)+1)} {
		if err := os.WriteFile(secretFile, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := config.Load(writeConfig(t, source), config.Overrides{}); err == nil {
			t.Fatal("empty or oversized credential accepted")
		}
	}
	t.Setenv("CREDENTIAL_PATH", filepath.Dir(secretFile))
	if _, err := config.Load(writeConfig(t, source), config.Overrides{}); err == nil {
		t.Fatal("directory credential accepted")
	}
	t.Setenv("CREDENTIAL_PATH", secretFile+"-missing")
	if _, err := config.Load(writeConfig(t, source), config.Overrides{}); err == nil || strings.Contains(err.Error(), secretFile) {
		t.Fatal("missing credential must fail without exposing its path")
	}
}

func TestExplicitZeroRenewalAndDifferentProviderDoNotInheritIncompatibleDefaults(t *testing.T) {
	cleanEnvironment(t)
	source := strings.Replace(validConfig, "dns: cloudflare", "dns: cloudflare\n  renew_days: 30", 1)
	source += "    renew_days: 0\n    dns: route53\n    env: {AWS_ACCESS_KEY_ID: aws-fixture}\n"
	loaded, err := config.Load(writeConfig(t, source), config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	certificate := loaded.Certificates[0]
	if certificate.RenewDays != 0 || len(certificate.Env) != 1 || certificate.Env["AWS_ACCESS_KEY_ID"] != "aws-fixture" {
		t.Fatal("explicit zero or provider isolation was lost")
	}
}

func TestOriginalExampleContract(t *testing.T) {
	cleanEnvironment(t)
	t.Setenv("CF_TOKEN_COM", "fixture-com-secret")
	t.Setenv("CF_TOKEN_NET", "fixture-net-secret")
	loaded, err := config.Load(filepath.Join("..", "..", "config.example.yaml"), config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Version != 1 || loaded.Scheduler.Cron != "23 3 * * *" || loaded.Scheduler.Concurrency != 1 ||
		!loaded.Scheduler.Retry.Enabled || !loaded.Scheduler.Retry.Jitter || !loaded.Docker.WatchEvents {
		t.Fatal("original scheduler/retry/watch_events contract was lost")
	}
	first, second := loaded.Certificates[0], loaded.Certificates[1]
	if first.DNS != "cloudflare" || first.KeyType != "ec256" || first.Cron != "15 2 * * *" ||
		first.Env["CLOUDFLARE_DNS_API_TOKEN"] != "fixture-com-secret" ||
		second.Env["CLOUDFLARE_DNS_API_TOKEN"] != "fixture-net-secret" || second.Cron != "45 4 * * *" {
		t.Fatal("original per-certificate policy/environment contract was lost")
	}
	if len(loaded.Defaults.CAs) != 2 || first.CA != "letsencrypt-staging" || second.CA != first.CA ||
		second.KeyType != "ec384" || second.RenewDays != 30 || first.AccountIdentity() != second.AccountIdentity() {
		t.Fatal("published multi-CA example lost shared account or independent certificate policy")
	}
}

func TestExplicitDockerHostAndTimezonePrecedence(t *testing.T) {
	cleanEnvironment(t)
	t.Setenv("DOCKER_HOST", "unix:///environment.sock")
	t.Setenv("TZ", "UTC")
	loaded, err := config.Load(writeConfig(t, "timezone: Asia/Tokyo\ndocker: {host: 'unix:///explicit.sock'}\n"+validConfig), config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Timezone != "UTC" || loaded.Docker.Host != "unix:///explicit.sock" {
		t.Fatal("special timezone or Docker host precedence was lost")
	}
}

func TestEnvironmentExpansionCannotInjectYAMLAndPreservesLiteralDollar(t *testing.T) {
	cleanEnvironment(t)
	t.Setenv("INJECTED_TOKEN", "literal-$dollar\ncertificates: []\nlogging: {level: fatal}")
	source := strings.Replace(validConfig, "fixture-token", "'${INJECTED_TOKEN}'", 1)
	source += `    deploy:
      - labels: {app: nginx}
        files: {key: {path: /etc/tls/key.pem}}
        commands: [[echo, 'literal $HOME']]
`
	loaded, err := config.Load(writeConfig(t, source), config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Certificates) != 1 || loaded.Logging.Level != "info" ||
		loaded.Certificates[0].Env["CF_DNS_API_TOKEN"] != os.Getenv("INJECTED_TOKEN") ||
		loaded.Certificates[0].Deploy[0].Commands[0][1] != "literal $HOME" {
		t.Fatal("expansion changed YAML structure or literal command arguments")
	}
}
