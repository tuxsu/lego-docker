package image_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/tuxsu/lego-docker/internal/cli"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/version"
)

func repositoryFile(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestCLIConfigurationFlagsAndInformationalCommands(t *testing.T) {
	for _, entry := range []struct {
		name string
		args []string
		code int
	}{
		{"default once", nil, 78},
		{"global flag before daemon", []string{"--config", "missing.yaml", "daemon"}, 78},
		{"config value is daemon", []string{"--config", "daemon", "issue"}, 78},
		{"help", []string{"--config", "missing.yaml", "--help"}, 0},
		{"daemon help", []string{"--config", "missing.yaml", "daemon", "--help"}, 0},
		{"help command", []string{"help", "daemon"}, 0},
		{"version", []string{"--config", "missing.yaml", "version"}, 0},
	} {
		t.Run(entry.name, func(t *testing.T) {
			t.Setenv("CONFIG_FILE", filepath.Join(t.TempDir(), "missing.yaml"))
			var stdout, stderr bytes.Buffer
			if code := cli.Execute(context.Background(), entry.args, &stdout, &stderr); code != entry.code {
				t.Fatalf("exit = %d; want %d; stderr = %s", code, entry.code, stderr.String())
			}
		})
	}
}

func TestContainerConfigurationUsesPublicSchemaAndSafeDefaults(t *testing.T) {
	t.Setenv("CF_DNS_API_TOKEN", "offline-test")
	configuration, err := config.Load("../../config.container.example.yaml", config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if configuration.Docker.Enabled || configuration.Scheduler.RunOnStart ||
		configuration.Storage.Path != "/data" || configuration.Lego.Binary != "/usr/bin/lego" ||
		configuration.Certificates[0].Server != "https://acme-staging-v02.api.letsencrypt.org/directory" {
		t.Fatal("container template must use mounted paths, staging, and opt-in Docker access")
	}
}

func TestComposeSelectsDaemonWithWritableRuntimeAndBoundedStop(t *testing.T) {
	var compose struct {
		Services map[string]struct {
			Command         []string `yaml:"command"`
			ReadOnly        bool     `yaml:"read_only"`
			StopGracePeriod string   `yaml:"stop_grace_period"`
			Restart         string   `yaml:"restart"`
			Tmpfs           []string `yaml:"tmpfs"`
			Volumes         []string `yaml:"volumes"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(repositoryFile(t, "compose.yaml")), &compose); err != nil {
		t.Fatal(err)
	}
	service := compose.Services["lego-manager"]
	if strings.Join(service.Command, ",") != "daemon" || !service.ReadOnly || service.StopGracePeriod != "45s" || service.Restart != "no" {
		t.Fatal("Compose must explicitly select daemon with a read-only root and 45s grace")
	}
	if !strings.Contains(strings.Join(service.Tmpfs, "\n"), "/run:rw,exec,nosuid,nodev,mode=0755") ||
		strings.Join(service.Volumes, ",") != "./config:/config:ro,./data:/data" {
		t.Fatal("runtime tmpfs must be executable and config/data must mount parent directories")
	}
	if repositoryFile(t, "rootfs/etc/s6-overlay/s6-rc.d/lego-manager/timeout-kill") != "35000\n" ||
		repositoryFile(t, "rootfs/etc/s6-overlay/s6-rc.d/lego-manager/timeout-finish") != "5000\n" {
		t.Fatal("service shutdown budget must leave time for bounded Manager cleanup")
	}
}

func TestBuildMetadataUsesRepositoryModule(t *testing.T) {
	for _, filename := range []string{"Dockerfile", "Makefile"} {
		content := repositoryFile(t, filename)
		for _, field := range []string{"Version", "Commit", "BuildDate", "LegoVersion"} {
			binding := "-X github.com/tuxsu/lego-docker/internal/version." + field + "="
			if !strings.Contains(content, binding) {
				t.Errorf("%s must inject build metadata using %s", filename, binding)
			}
		}
	}
}

func TestBuildInputsArePinnedAndRuntimeHasNoBusyBox(t *testing.T) {
	dockerfile := repositoryFile(t, "Dockerfile")
	pin := regexp.MustCompile(`(?m)^ARG LEGO_IMAGE=goacme/lego:v[0-9]+\.[0-9]+\.[0-9]+@sha256:[a-f0-9]{64}$`)
	if len(pin.FindAllString(dockerfile, -1)) != 1 || !strings.Contains(dockerfile, "FROM ${LEGO_IMAGE} AS lego") ||
		!strings.Contains(repositoryFile(t, "Makefile"), "internal/version.LegoVersion=$(LEGO_VERSION)") {
		t.Fatal("builds must share one pinned Lego image and version")
	}
	if strings.Count(dockerfile, "ARG VERSION="+version.Version+"\n") != 2 ||
		!strings.Contains(repositoryFile(t, "Makefile"), "VERSION ?= "+version.Version+"\n") {
		t.Fatal("Dockerfile and Makefile defaults must match the Manager version")
	}
	for _, line := range strings.Split(dockerfile, "\n") {
		if !strings.HasPrefix(line, "FROM ") {
			continue
		}
		parts := strings.Fields(line)
		for _, part := range parts[1:] {
			if strings.HasPrefix(part, "--") {
				continue
			}
			if strings.Contains(part, ":") && !regexp.MustCompile(`@sha256:[a-f0-9]{64}$`).MatchString(part) {
				t.Fatalf("unfixed image reference: %s", part)
			}
			break
		}
	}
	for _, contract := range []string{
		"CGO_ENABLED=0", "-trimpath", "-buildvcs=false", "export GOARM=7",
		"internal/version.Version=", "internal/version.Commit=", "internal/version.BuildDate=",
		"internal/version.LegoVersion=${lego_version%@*}", "COPY --from=lego /lego /usr/bin/lego",
		"S6_KILL_GRACETIME=3000", "STOPSIGNAL SIGTERM",
		`ENTRYPOINT ["/usr/local/bin/entrypoint"]`, "CMD []",
	} {
		if !strings.Contains(dockerfile, contract) {
			t.Errorf("missing build contract %q", contract)
		}
	}
	if len(strings.Fields(repositoryFile(t, "build/s6-overlay.sha256"))) != 8 {
		t.Fatal("all four s6 archive checksums must be fixed")
	}
	if !strings.Contains(repositoryFile(t, "build/runtime-rootfs.sh"), "apk del --no-network busybox busybox-binsh") {
		t.Fatal("remove BusyBox itself; deleting cron symlinks leaves a runnable crond applet")
	}
}

func TestRuntimePackageLockHasCompleteDistinctArchitectureInputs(t *testing.T) {
	packages := make(map[string]map[string]bool)
	for _, line := range strings.Split(strings.TrimSpace(repositoryFile(t, "build/runtime-apks.lock")), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 4 || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(fields[1]) {
			t.Fatalf("invalid runtime package pin: %q", line)
		}
		if fields[0] != "x86_64" && fields[0] != "aarch64" && fields[0] != "armv7" {
			t.Fatalf("unsupported APK architecture: %s", fields[0])
		}
		size, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || size < 1 || !strings.HasSuffix(fields[3], ".apk") || strings.Contains(fields[3], "/") {
			t.Fatalf("invalid package size/name: %q", line)
		}
		if packages[fields[0]] == nil {
			packages[fields[0]] = make(map[string]bool)
		}
		if packages[fields[0]][fields[3]] {
			t.Fatalf("duplicate package: %q", line)
		}
		packages[fields[0]][fields[3]] = true
	}
	if len(packages) != 3 {
		t.Fatal("all three APK architectures must be locked")
	}
	for architecture, names := range packages {
		if len(names) != 13 || !names["bash-5.3.9-r1.apk"] || !names["coreutils-9.11-r0.apk"] || !names["sed-4.9-r2.apk"] {
			t.Fatalf("%s must contain the fixed 13-package standard shell/utilities closure", architecture)
		}
	}
}

func TestRuntimeBundlesSelectExactlyOneForegroundOwner(t *testing.T) {
	for _, mode := range []string{"once", "daemon"} {
		for _, bundle := range []string{"user", "user2"} {
			base := "rootfs/etc/lego-manager/bundles/" + mode + "/" + bundle
			if repositoryFile(t, base+"/type") != "bundle\n" {
				t.Fatalf("%s must be an s6 runtime bundle", base)
			}
			entries, err := os.ReadDir(filepath.Join("..", "..", base, "contents.d"))
			if err != nil {
				t.Fatal(err)
			}
			var services []string
			for _, entry := range entries {
				if !strings.HasPrefix(entry.Name(), ".") {
					services = append(services, entry.Name())
				}
			}
			expected := ""
			if mode == "daemon" && bundle == "user" {
				expected = "lego-manager"
			}
			if strings.Join(services, ",") != expected {
				t.Fatalf("%s services = %v; want %q", base, services, expected)
			}
		}
	}
	if _, err := os.Stat("../../rootfs/etc/s6-overlay/s6-rc.d/user"); !os.IsNotExist(err) {
		t.Fatal("legacy user bundle overrides runtime bundle selection")
	}
}
