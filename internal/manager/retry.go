package manager

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/logging"
	"github.com/tuxsu/lego-docker/internal/storage"
)

type daemonRun struct {
	clock     Clock
	trigger   time.Time
	retryOnly bool
	startup   bool
	reconcile bool
}

type daemonRunKey struct{}

func (manager *Manager) retryPending(retry *RetryState) bool {
	settings := manager.configuration.Scheduler.Retry
	return retry != nil && retry.NextRetry != nil && settings.Enabled &&
		(settings.MaxAttempts == 0 || retry.Attempts < uint64(settings.MaxAttempts))
}

func (manager *Manager) retryEligible(policy config.Certificate, phase string, retry *RetryState) bool {
	return manager.retryPending(retry) && retry.Key == manager.retryKey(policy, phase) &&
		(phase != "deployment" || manager.configuration.Docker.Enabled && len(policy.Deploy) != 0)
}

func (manager *Manager) taskPhases(ctx context.Context, name string) (bool, bool, error) {
	run, daemon := ctx.Value(daemonRunKey{}).(daemonRun)
	if !daemon || !run.retryOnly && !run.startup {
		return true, true, nil
	}
	_, release, err := manager.lockCertificate(ctx, name)
	if err != nil {
		return false, false, err
	}
	defer release()
	state, err := readScheduler(filepath.Join(manager.configuration.Storage.Path, "state", name, "scheduler.json"))
	if err != nil {
		return false, false, err
	}
	for _, policy := range manager.configuration.Certificates {
		if policy.Name != name {
			continue
		}
		certificatePending := state.CertificateRetry != nil && state.CertificateRetry.Result != "success" &&
			state.CertificateRetry.Key == manager.retryKey(policy, "certificate")
		deploymentPending := state.DeploymentRetry != nil && state.DeploymentRetry.Result != "success" &&
			state.DeploymentRetry.Key == manager.retryKey(policy, "deployment") && manager.configuration.Docker.Enabled && len(policy.Deploy) != 0
		if run.startup && (certificatePending || deploymentPending) {
			return certificatePending || manager.configuration.Scheduler.RunOnStart || manager.nativeFingerprint(policy) == "",
				deploymentPending, nil
		}
		if !run.retryOnly {
			return true, true, nil
		}
		now := operationNow(ctx)
		return certificatePending && manager.retryPending(state.CertificateRetry) && !now.Before(*state.CertificateRetry.NextRetry),
			deploymentPending && manager.retryPending(state.DeploymentRetry) && !now.Before(*state.DeploymentRetry.NextRetry), nil
	}
	return false, false, nil
}

func operationNow(ctx context.Context) time.Time {
	if run, ok := ctx.Value(daemonRunKey{}).(daemonRun); ok && run.clock != nil {
		return run.clock.Now().UTC()
	}
	return time.Now().UTC()
}

func (manager *Manager) nativeFingerprint(policy config.Certificate) string {
	directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
	snapshot, err := certificate.ReadNative(directory, policy, time.Now())
	if err == nil {
		return snapshot.Metadata.Fingerprint
	}
	return ""
}

func (manager *Manager) retryKey(policy config.Certificate, phase string) string {
	var identity any
	if phase == "certificate" {
		identity = struct {
			Name      string
			CA        certificate.CAIdentity
			Domains   []string
			DNS       string
			KeyType   string
			RenewDays int
			Binary    string
		}{policy.Name, certificate.SelectedCA(policy), policy.Domains, policy.DNS,
			policy.KeyType, policy.RenewDays, manager.configuration.Lego.Binary}
	} else {
		material := manager.nativeFingerprint(policy)
		if material == "" {
			directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
			if metadata, err := certificate.NewStore(manager.configuration.Storage.Path, policy).Inspect(directory, time.Now()); err == nil {
				material = metadata.Fingerprint
			}
		}
		commands := make([][][]string, len(policy.Deploy))
		for index, target := range policy.Deploy {
			commands[index] = target.Commands
		}
		identity = struct {
			Targets  []config.Target
			Commands [][][]string
			Host     string
			Material string
			Domains  []string
			CA       certificate.CAIdentity
			KeyType  string
		}{policy.Deploy, commands, manager.configuration.Docker.Host, material, policy.Domains, certificate.SelectedCA(policy), policy.KeyType}
	}
	data, _ := json.Marshal(identity)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func (manager *Manager) retryDelay(state RetryState) time.Duration {
	settings := manager.configuration.Scheduler.Retry
	base := float64(settings.InitialInterval) * math.Pow(settings.Multiplier, float64(state.Attempts-1))
	if math.IsInf(base, 1) || base >= float64(settings.MaxInterval) {
		base = float64(settings.MaxInterval)
	}
	if settings.Jitter {
		digest := sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%s", state.Key, state.Attempts, state.LastAttempt.Format(time.RFC3339Nano))))
		base *= 0.5 + 0.5*(float64(binary.BigEndian.Uint64(digest[:8]))/float64(^uint64(0)))
	}
	if base >= float64(settings.MaxInterval) {
		return settings.MaxInterval
	}
	return max(time.Nanosecond, time.Duration(base))
}

func (manager *Manager) retryOutcome(state *RetryState, now time.Time, err error) {
	state.FinishedAt, state.NextRetry = &now, nil
	state.Result, state.Classification = "success", ""
	if err == nil {
		return
	}
	state.Result, state.Classification = "failed", "transient"
	settings := manager.configuration.Scheduler.Retry
	switch {
	case errors.Is(err, ErrPermanent) || errors.Is(err, certificate.ErrSchema):
		state.Classification = "permanent"
	case !settings.Enabled:
		state.Classification = "disabled"
	case settings.MaxAttempts > 0 && state.Attempts >= uint64(settings.MaxAttempts):
		state.Classification = "exhausted"
	default:
		due := now.Add(manager.retryDelay(*state))
		state.NextRetry = &due
	}
}

func (manager *Manager) operation(ctx context.Context, policy config.Certificate, phase string, checkRenewal bool, execute func(context.Context, *RetryState) error) (result error) {
	requested := operationNow(ctx)
	ctx, release, err := manager.lockCertificate(ctx, policy.Name)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, release()) }()
	path := filepath.Join(manager.configuration.Storage.Path, "state", policy.Name, "scheduler.json")
	state, err := readScheduler(path)
	if err != nil {
		return err
	}
	run, daemon := ctx.Value(daemonRunKey{}).(daemonRun)
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) && !daemon {
		return execute(ctx, nil)
	}
	retry := &state.CertificateRetry
	if phase == "deployment" {
		retry = &state.DeploymentRetry
	}
	key := manager.retryKey(policy, phase)
	material := manager.nativeFingerprint(policy)
	previous := *retry
	if previous != nil && previous.Key != key {
		previous = nil
	}
	now := operationNow(ctx)
	settings := manager.configuration.Scheduler.Retry
	exhausted := previous != nil && previous.Result != "success" && (previous.Classification == "exhausted" ||
		settings.MaxAttempts > 0 && previous.Attempts >= uint64(settings.MaxAttempts))
	if daemon {
		if previous != nil {
			if !run.reconcile && previous.FinishedAt != nil && !previous.FinishedAt.Before(run.trigger) {
				return nil
			}
			if exhausted && (run.startup || run.retryOnly || run.reconcile) {
				return nil
			}
			if previous.Classification == "permanent" &&
				(phase != "certificate" || material == "" || material == previous.Material) {
				return nil
			}
			if manager.configuration.Scheduler.Retry.Enabled && previous.NextRetry != nil {
				if now.Before(*previous.NextRetry) {
					return nil
				}
			} else if run.retryOnly {
				return nil
			}
		} else if run.retryOnly {
			return nil
		}
	} else if previous != nil && previous.FinishedAt != nil && previous.FinishedAt.After(requested) {
		return nil
	}
	attempts := uint64(1)
	var pending *RetryState
	if previous != nil && previous.Result != "success" {
		pending = previous
		if !exhausted || run.retryOnly {
			attempts = previous.Attempts
			if attempts < ^uint64(0) {
				attempts++
			}
		}
		if daemon {
			checkRenewal = previous.CheckRenewal
		}
	}
	*retry = &RetryState{
		Key: key, Attempts: attempts, Result: "unknown", Classification: "interrupted",
		LastAttempt: &now, CheckRenewal: checkRenewal, Material: material,
	}
	if settings.Enabled && (settings.MaxAttempts == 0 || attempts < uint64(settings.MaxAttempts)) {
		due := now.Add(manager.retryDelay(**retry))
		(*retry).NextRetry = &due
	}
	if phase == "certificate" {
		state.LastCheck, state.Certificate = now, "unknown"
	} else {
		state.Deployment = "unknown"
	}
	if err := storage.WriteJSON(path, state); err != nil {
		return err
	}
	logger := logging.FromContext(ctx, manager.logger).With(zap.String("phase", phase), zap.Uint64("attempts", attempts))
	logger.Info("retry attempt started")
	defer func() {
		panicked := recover()
		if panicked != nil {
			result = fmt.Errorf("task panicked")
		}
		manager.retryOutcome(*retry, operationNow(ctx), result)
		if phase == "certificate" {
			state.Certificate = (*retry).Result
		} else {
			state.Deployment = (*retry).Result
		}
		saveError := storage.WriteJSON(path, state)
		result = errors.Join(result, saveError)
		logger.Info("retry attempt completed", zap.String("result", (*retry).Result),
			zap.String("classification", (*retry).Classification), zap.Any("next_retry", (*retry).NextRetry),
			zap.Bool("state_saved", saveError == nil))
		if panicked != nil {
			panic(panicked)
		}
	}()
	return execute(ctx, pending)
}
