package manager_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
	"golang.org/x/sys/unix"

	"lego-manager/internal/config"
)

func buildObservableManager(test *testing.T) string {
	test.Helper()
	executable := filepath.Join(test.TempDir(), "manager")
	build := exec.Command("go", "build", "-o", executable, "./cmd/manager")
	build.Dir = filepath.Join("..", "..")
	if output, err := build.CombinedOutput(); err != nil {
		test.Fatalf("build main: %v %s", err, output)
	}
	return executable
}

func awaitFileText(test *testing.T, filename, expected string) {
	test.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		data, _ := os.ReadFile(filename)
		if strings.Contains(string(data), expected) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	test.Fatalf("did not observe %q in %s", expected, filename)
}

func TestProductionSIGHUPReloadsOnlyLevelWithPrecedence(test *testing.T) {
	executable := buildObservableManager(test)
	for _, mode := range []string{"file", "environment", "CLI"} {
		test.Run(mode, func(test *testing.T) {
			filename, _, _ := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			heartbeat := filepath.Join(test.TempDir(), "heartbeat")
			test.Setenv("FIXTURE_HEARTBEAT", heartbeat)
			configuration.Certificates[0].Env["FIXTURE_MODE"] = "wait"
			source, _ := yaml.Marshal(configuration)
			if err := os.WriteFile(filename, source, 0600); err != nil {
				test.Fatal(err)
			}
			arguments := []string{"daemon", "--config", filename, "--no-deploy"}
			expected := "debug"
			if mode != "file" {
				test.Setenv("LOG_LEVEL", "debug")
			}
			if mode == "CLI" {
				arguments = append(arguments, "--log-level", "info")
				expected = "info"
			}
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, executable, arguments...)
			logPath := filepath.Join(test.TempDir(), "output")
			output, err := os.Create(logPath)
			if err != nil {
				test.Fatal(err)
			}
			defer output.Close()
			command.Stdout, command.Stderr = output, output
			if err := command.Start(); err != nil {
				test.Fatal(err)
			}
			defer func() { _ = command.Process.Kill() }()
			awaitFileText(test, logPath, "daemon started")
			awaitFileText(test, heartbeat, " ")
			replacement := filename + ".replacement"
			source = []byte("logging: {level: debug, format: invalid}\ncertificates: '${MISSING_RELOAD_ONLY}'\n")
			if err := os.WriteFile(replacement, source, 0600); err != nil {
				test.Fatal(err)
			}
			if err := os.Rename(replacement, filename); err != nil {
				test.Fatal(err)
			}
			if err := command.Process.Signal(syscall.SIGHUP); err != nil {
				test.Fatal(err)
			}
			awaitFileText(test, logPath, `"log_level":"`+expected+`"`)
			if mode == "file" {
				if err := os.WriteFile(filename, []byte("logging: {level: private-invalid-level}\n"), 0600); err != nil {
					test.Fatal(err)
				}
				if err := command.Process.Signal(syscall.SIGHUP); err != nil {
					test.Fatal(err)
				}
				awaitFileText(test, logPath, "log level reload rejected")
			}
			if err := command.Process.Signal(syscall.SIGTERM); err != nil {
				test.Fatal(err)
			}
			if err := command.Wait(); err != nil {
				test.Fatalf("level-only reload broke original task or shutdown: %v", err)
			}
			data, _ := os.ReadFile(logPath)
			if !bytes.Contains(data, []byte("daemon stopped")) || bytes.Contains(data, []byte("private-invalid-level")) {
				test.Fatalf("missing graceful shutdown or unsafe reload error: %s", data)
			}
		})
	}
}

func TestProductionShutdownDeadlineWithBlockedOutput(test *testing.T) {
	executable := buildObservableManager(test)
	filename, _, _ := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "flood"
	source, _ := yaml.Marshal(configuration)
	if err := os.WriteFile(filename, source, 0600); err != nil {
		test.Fatal(err)
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		test.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	capacity, err := unix.FcntlInt(reader.Fd(), unix.F_SETPIPE_SZ, 4096)
	if err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable, "daemon", "--config", filename, "--no-deploy")
	var diagnostics bytes.Buffer
	command.Stdout, command.Stderr = writer, &diagnostics
	if err := command.Start(); err != nil {
		test.Fatal(err)
	}
	defer func() { _ = command.Process.Kill() }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		available, err := unix.IoctlGetInt(int(reader.Fd()), unix.TIOCINQ)
		if err != nil {
			test.Fatal(err)
		}
		if available >= capacity {
			break
		}
		if time.Now().After(deadline) {
			test.Fatal("fixture did not block the production output pipe")
		}
		time.Sleep(10 * time.Millisecond)
	}
	begin := time.Now()
	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		test.Fatal(err)
	}
	err = command.Wait()
	var exit *exec.ExitError
	elapsed := time.Since(begin)
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || elapsed < 29*time.Second || elapsed >= 35*time.Second ||
		!strings.Contains(diagnostics.String(), "shutdown exceeded 30s") {
		test.Fatalf("shutdown deadline: exit=%v elapsed=%s stderr=%s", err, elapsed, diagnostics.String())
	}
}
