package lego

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"lego-manager/internal/config"
	"lego-manager/internal/logging"
	"lego-manager/internal/storage"
)

func NativePath(dataDirectory string, policy config.Certificate) string {
	identity := sha256.Sum256([]byte(policy.Server))
	return filepath.Join(dataDirectory, "lego", policy.Name, hex.EncodeToString(identity[:]), policy.KeyType)
}

func Run(ctx context.Context, binary, dataDirectory string, policy config.Certificate, logger *zap.Logger) error {
	return run(ctx, binary, dataDirectory, policy, logger, false)
}

func Renew(ctx context.Context, binary, dataDirectory string, policy config.Certificate, logger *zap.Logger, force bool) error {
	return run(ctx, binary, dataDirectory, policy, logger, force)
}

func run(ctx context.Context, binary, dataDirectory string, policy config.Certificate, logger *zap.Logger, force bool) error {
	directory := NativePath(dataDirectory, policy)
	if err := storage.EnsureDir(directory); err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.ContainsAny(executable, " \t\r\n") {
		return fmt.Errorf("Lego deploy-hook requires a Manager executable path without whitespace")
	}
	arguments := []string{
		"run", "--path", directory, "--server", policy.Server, "--email", policy.Email,
		"--dns", policy.DNS, "--key-type", strings.ToUpper(policy.KeyType), "--cert.name", policy.Name,
		"--accept-tos", "--force-cert-domains", "--deploy-hook", executable + " hook",
	}
	for _, domain := range policy.Domains {
		arguments = append(arguments, "--domains", domain)
	}
	if policy.RenewDays > 0 {
		arguments = append(arguments, "--renew-days", strconv.Itoa(policy.RenewDays))
	}
	if force {
		arguments = append(arguments, "--renew-force")
	}
	arguments = appendEAB(arguments, policy.EAB())
	command := exec.CommandContext(ctx, binary, arguments...)
	command.Env = environment(dataDirectory, policy)
	command.WaitDelay = 2 * time.Second
	start, cleanup, err := configureProcess(command)
	if err != nil {
		return err
	}
	defer cleanup()
	stdout := logging.NewLineWriter(logger, "stdout")
	stderr := logging.NewLineWriter(logger, "stderr")
	command.Stdout, command.Stderr = stdout, stderr
	if err := start(); err != nil {
		return errors.Join(fmt.Errorf("start Lego process: %w", err), stdout.Close(), stderr.Close())
	}
	waitErr := command.Wait()
	closeErr := errors.Join(stdout.Close(), stderr.Close())
	logger.Info("Lego process completed", zap.Int("exit_code", command.ProcessState.ExitCode()))
	if waitErr != nil {
		if ctx.Err() != nil {
			return errors.Join(ctx.Err(), closeErr)
		}
		var exit *exec.ExitError
		if errors.As(waitErr, &exit) {
			return errors.Join(fmt.Errorf("Lego exited with code %d: %w", exit.ExitCode(), waitErr), closeErr)
		}
		return errors.Join(fmt.Errorf("Lego process could not complete: %w", waitErr), closeErr)
	}
	return errors.Join(ctx.Err(), closeErr)
}

func environment(dataDirectory string, policy config.Certificate) []string {
	values := make(map[string]string)
	for _, entry := range os.Environ() {
		name, value, found := strings.Cut(entry, "=")
		if runtime.GOOS == "windows" {
			name = strings.ToUpper(name)
		}
		if found && !strings.HasPrefix(strings.ToUpper(name), "LEGO_") && !strings.HasPrefix(strings.ToUpper(name), "MANAGER_") {
			values[name] = value
		}
	}
	for name, value := range policy.Env {
		if runtime.GOOS == "windows" {
			name = strings.ToUpper(name)
		}
		if !strings.HasPrefix(strings.ToUpper(name), "LEGO_") && !strings.HasPrefix(strings.ToUpper(name), "MANAGER_") {
			values[name] = value
		}
	}
	values["MANAGER_CERT_NAME"] = policy.Name
	values["MANAGER_DATA_DIR"] = dataDirectory
	values["MANAGER_SERVER"] = policy.Server
	values["MANAGER_KEY_TYPE"] = policy.KeyType
	values["MANAGER_DOMAINS"] = strings.Join(policy.Domains, ",")
	environment := make([]string, 0, len(values))
	for name, value := range values {
		environment = append(environment, name+"="+value)
	}
	sort.Strings(environment)
	return environment
}
