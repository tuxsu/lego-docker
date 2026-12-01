package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/tuxsu/lego-docker/internal/cli"
	"github.com/tuxsu/lego-docker/internal/config"
)

func TestPublishedExamplesUsePublicConfigurationAndCLI(t *testing.T) {
	for _, name := range []string{"CONFIG_FILE", "DATA_DIR", "TZ", "LOG_LEVEL", "LOG_FORMAT", "DOCKER_HOST"} {
		t.Setenv(name, "")
	}
	t.Setenv("CF_TOKEN_COM", "example-com-fixture-secret")
	t.Setenv("CF_TOKEN_NET", "example-net-fixture-secret")
	t.Setenv("CF_DNS_API_TOKEN", "container-fixture-secret")
	credential := filepath.Join(t.TempDir(), "dns-token")
	if err := os.WriteFile(credential, []byte("file-fixture-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CF_TOKEN_FILE", credential)
	for _, name := range []string{"config.example.yaml", "config.container.example.yaml", "examples/config.yaml", "examples/provider-file.yaml"} {
		t.Run(name, func(t *testing.T) {
			filename := filepath.Join("..", "..", filepath.FromSlash(name))
			data := filepath.Join(t.TempDir(), "data")
			loaded, err := config.Load(filename, config.Overrides{DataDir: data})
			if err != nil {
				t.Fatal(err)
			}
			for _, certificate := range loaded.Certificates {
				if certificate.Server != "https://acme-staging-v02.api.letsencrypt.org/directory" {
					t.Fatal("published examples must opt in to production explicitly")
				}
				for _, target := range certificate.Deploy {
					if target.Name == "haproxy" && (target.Files["pem"].UID != 99 || target.Files["pem"].GID != 99 || target.Files["pem"].Mode != 0600) {
						t.Fatal("HAProxy needs sustainable private-key ownership")
					}
				}
			}
			var stdout, stderr bytes.Buffer
			arguments := []string{"validate", "--config", filename, "--data-dir", data, "--log-format", "json"}
			if code := cli.Execute(context.Background(), arguments, &stdout, &stderr); code != 0 {
				t.Fatalf("validate exit=%d stderr=%s", code, stderr.String())
			}
			var result map[string]any
			if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result["data_dir"] != data || result["certificates"] != float64(len(loaded.Certificates)) {
				t.Fatalf("validate did not report the effective example: %v", result)
			}
			if _, err := os.Stat(data); !os.IsNotExist(err) {
				t.Fatal("validate created persistent data")
			}
			for _, format := range []string{"json", "text"} {
				stdout.Reset()
				stderr.Reset()
				arguments = []string{"status", "--config", filename, "--data-dir", data, "--name", loaded.Certificates[0].Name, "--output", format}
				if code := cli.Execute(context.Background(), arguments, &stdout, &stderr); code != 0 {
					t.Fatalf("status %s exit=%d stderr=%s", format, code, stderr.String())
				}
				if format == "json" {
					var statuses []struct {
						Name  string `json:"name"`
						State string `json:"state"`
					}
					if err := json.Unmarshal(stdout.Bytes(), &statuses); err != nil || len(statuses) != 1 ||
						statuses[0].Name != loaded.Certificates[0].Name || statuses[0].State != "missing" {
						t.Fatalf("unexpected status: %s (%v)", stdout.String(), err)
					}
				} else if !strings.Contains(stdout.String(), loaded.Certificates[0].Name+": missing") {
					t.Fatalf("unexpected text status: %s", stdout.String())
				}
				for _, secret := range loaded.Secrets() {
					if strings.Contains(stdout.String()+stderr.String(), secret) {
						t.Fatal("example output exposed a credential")
					}
				}
			}
		})
	}
}

func TestPublishedServiceMountsMatchConfiguredDeployments(t *testing.T) {
	t.Setenv("TZ", "")
	t.Setenv("CF_TOKEN_COM", "compose-fixture-secret")
	configuration, err := config.Load("../../examples/config.yaml", config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile("../../examples/compose.services.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var overlay struct {
		Services map[string]struct {
			Image   string            `yaml:"image"`
			Labels  map[string]string `yaml:"labels"`
			Volumes []string          `yaml:"volumes"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(content, &overlay); err != nil {
		t.Fatal(err)
	}
	for _, target := range configuration.Certificates[0].Deploy {
		service, exists := overlay.Services[target.Name]
		if !exists || !strings.Contains(service.Image, "@sha256:") {
			t.Fatalf("missing pinned service for %s", target.Name)
		}
		for label, value := range target.Labels {
			if service.Labels[label] != value {
				t.Fatalf("service %s does not match deployment label %s", target.Name, label)
			}
		}
		for _, file := range target.Files {
			writable := false
			for _, volume := range service.Volumes {
				parts := strings.Split(volume, ":")
				if len(parts) >= 2 && strings.HasPrefix(file.Path, strings.TrimSuffix(parts[1], "/")+"/") &&
					(len(parts) == 2 || parts[2] != "ro") {
					writable = true
				}
			}
			if !writable {
				t.Fatalf("service %s needs a writable directory for %s", target.Name, file.Path)
			}
		}
	}
	for name, configurationPath := range map[string]string{
		"nginx":   "./examples/nginx.conf",
		"haproxy": "./examples/haproxy.cfg",
	} {
		content, err := os.ReadFile(filepath.Join("../..", configurationPath))
		if err != nil {
			t.Fatal(err)
		}
		for _, target := range configuration.Certificates[0].Deploy {
			if target.Name == name {
				for _, file := range target.Files {
					if !strings.Contains(string(content), file.Path) {
						t.Fatalf("%s configuration does not use deployed file %s", name, file.Path)
					}
				}
			}
		}
	}
}
