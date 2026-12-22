package lego

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/logging"
	"github.com/tuxsu/lego-docker/internal/storage"
)

func NativePath(dataDirectory string, policy config.Certificate) string {
	return filepath.Join(dataDirectory, "lego", AccountID(certificate.SelectedCA(policy)))
}

func AccountID(identity certificate.CAIdentity) string {
	encoded, _ := json.Marshal(identity)
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func Run(ctx context.Context, binary, dataDirectory string, policy config.Certificate, logger *zap.Logger) error {
	return run(ctx, binary, dataDirectory, policy, logger, false)
}

func Renew(ctx context.Context, binary, dataDirectory string, policy config.Certificate, logger *zap.Logger, force bool) error {
	return run(ctx, binary, dataDirectory, policy, logger, force)
}

func run(ctx context.Context, binary, dataDirectory string, policy config.Certificate, logger *zap.Logger, force bool) (result error) {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.ContainsAny(executable, " \t\r\n") {
		return fmt.Errorf("Lego deploy-hook requires a Manager executable path without whitespace")
	}
	directory := NativePath(dataDirectory, policy)
	if err := storage.EnsureDir(directory); err != nil {
		return err
	}
	release, err := storage.Lock(ctx, filepath.Join(dataDirectory, "locks", "accounts", filepath.Base(directory)+".lock"))
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, release()) }()
	firstUse, err := prepareAccount(ctx, binary, dataDirectory, directory, policy, logger)
	if err != nil {
		return err
	}
	arguments := []string{
		"run", "--path", directory, "--server", policy.AccountIdentity().Server(), "--email", policy.AccountIdentity().Email(),
		"--account-id", filepath.Base(directory),
		"--dns", policy.DNS, "--key-type", strings.ToUpper(policy.KeyType), "--cert.name", certificate.NativeName(policy.Name, policy.KeyType),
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
	mayHaveRegistered, err := execute(ctx, binary, dataDirectory, policy, logger, arguments, "", firstUse)
	if err != nil {
		if firstUse && !mayHaveRegistered {
			err = errors.Join(err, os.Remove(filepath.Join(dataDirectory, "state", "accounts", filepath.Base(directory)+".json")))
		}
		return err
	}
	return validateAccount(directory, policy)
}

// The first result is conservative when the registration outcome is unknown.
func execute(ctx context.Context, binary, dataDirectory string, policy config.Certificate, logger *zap.Logger, arguments []string, input string, firstUse bool) (bool, error) {
	command := exec.CommandContext(ctx, binary, arguments...)
	command.Env = environment(dataDirectory, policy)
	command.Stdin = strings.NewReader(input)
	command.WaitDelay = 2 * time.Second
	start, cleanup, err := configureProcess(command)
	if err != nil {
		return false, err
	}
	defer cleanup()
	stdout := logging.NewLineWriter(logger, "stdout")
	stderr := logging.NewLineWriter(logger, "stderr")
	command.Stdout, command.Stderr = stdout, stderr
	var registration registrationOutput
	if firstUse {
		command.Env = append(command.Env, "LEGO_LOG_FORMAT=json")
		command.Stdout = io.MultiWriter(stdout, &registration)
	}
	if err := start(); err != nil {
		return command.Process != nil, errors.Join(fmt.Errorf("start Lego process: %w", err), stdout.Close(), stderr.Close())
	}
	waitErr := command.Wait()
	closeErr := errors.Join(stdout.Close(), stderr.Close())
	logger.Info("Lego process completed", zap.Int("exit_code", command.ProcessState.ExitCode()))
	if waitErr != nil {
		if ctx.Err() != nil {
			return true, errors.Join(ctx.Err(), closeErr)
		}
		var exit *exec.ExitError
		if errors.As(waitErr, &exit) {
			failure := errors.Join(fmt.Errorf("Lego exited with code %d: %w", exit.ExitCode(), waitErr), closeErr)
			if firstUse && exit.ExitCode() == 1 && registration.clientSetupFailed() {
				cleanupErr := removeEmptyAccountParents(NativePath(dataDirectory, policy))
				return cleanupErr != nil, errors.Join(failure, cleanupErr)
			}
			return true, failure
		}
		return true, errors.Join(fmt.Errorf("Lego process could not complete: %w", waitErr), closeErr)
	}
	return true, errors.Join(ctx.Err(), closeErr)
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
	values["MANAGER_SERVER"] = policy.AccountIdentity().Server()
	values["MANAGER_ACCOUNT_ID"] = filepath.Base(NativePath(dataDirectory, policy))
	values["MANAGER_CA_NAME"] = policy.AccountIdentity().Name()
	values["MANAGER_CA_EMAIL"] = policy.AccountIdentity().Email()
	values["MANAGER_KEY_TYPE"] = policy.KeyType
	values["MANAGER_DOMAINS"] = strings.Join(policy.Domains, ",")
	environment := make([]string, 0, len(values))
	for name, value := range values {
		environment = append(environment, name+"="+value)
	}
	sort.Strings(environment)
	return environment
}
