package manager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/logging"
)

func (manager *Manager) Renew(ctx context.Context, name string, force bool) (result error) {
	if force && name == "" {
		return fmt.Errorf("forced renewal requires a managed certificate name")
	}
	ctx, release, err := manager.ownPolicy(ctx)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, release()) }()
	found := name == ""
	var failures []error
	for _, policy := range manager.configuration.Certificates {
		if name != "" && policy.Name != name {
			continue
		}
		found = true
		if err := manager.renewOne(ctx, policy, force); err != nil {
			failures = append(failures, fmt.Errorf("certificate %s: %w", policy.Name, err))
		}
	}
	if !found {
		return fmt.Errorf("unknown managed certificate name")
	}
	return errors.Join(failures...)
}

func (manager *Manager) renewOne(ctx context.Context, policy config.Certificate, force bool) (result error) {
	ctx, _, finish := logging.Task(ctx, manager.logger, "renew", policy.Name, manager.caLogFields(policy)...)
	defer finish(&result)
	return manager.operation(ctx, policy, "certificate", true, func(ctx context.Context, _ *RetryState) error {
		return manager.renewLocked(ctx, policy, force)
	})
}

func (manager *Manager) renewLocked(ctx context.Context, policy config.Certificate, force bool) error {
	directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
	store := certificate.NewStore(manager.configuration.Storage.Path, policy)
	existing, err := store.Inspect(directory, time.Now())
	if err != nil {
		if errors.Is(err, certificate.ErrSchema) {
			return permanent(err)
		}
		return fmt.Errorf("renew requires existing validated materials for selected CA; use issue: %w", err)
	}
	if !existing.MatchesCA(policy) {
		return fmt.Errorf("renew requires existing materials for the configured CA identity; use issue")
	}
	_, recoveryError := store.Recover(directory, time.Now())
	if errors.Is(recoveryError, certificate.ErrSchema) {
		return permanent(recoveryError)
	}
	if recoveryError != nil {
		if _, err := certificate.ReadNative(directory, policy, time.Now()); err == nil {
			return recoveryError
		}
	}
	if existing.KeyType == policy.KeyType {
		native, err := certificate.InspectNative(directory, policy, time.Now())
		if err != nil {
			return fmt.Errorf("native renewal materials must be restored before renewal: %w", err)
		}
		if err := lego.PrepareRenewal(directory, *native); err != nil {
			return err
		}
	} else {
		for _, suffix := range []string{".crt", ".key", ".issuer.crt", ".json"} {
			if _, err := os.Lstat(filepath.Join(directory, certificate.NativeName(policy.Name, policy.KeyType)+suffix)); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("new key type native identity is not empty; recover before renewal")
			}
		}
	}
	return manager.runAndPublish(ctx, policy, force, existing.Fingerprint)
}

func (manager *Manager) runAndPublish(ctx context.Context, policy config.Certificate, force bool, previousFingerprint string) error {
	if _, err := exec.LookPath(manager.configuration.Lego.Binary); err != nil {
		return permanent(fmt.Errorf("Lego executable unavailable: %w", err))
	}
	operation := "renew"
	if previousFingerprint == "" {
		operation = "issue"
	}
	logger := logging.FromContext(ctx, manager.logger).With(zap.String("certificate", policy.Name), zap.String("operation", operation))
	directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
	store := certificate.NewStore(manager.configuration.Storage.Path, policy)
	previous, _ := store.Inspect(directory, time.Now())
	processError := lego.Renew(ctx, manager.configuration.Lego.Binary, manager.configuration.Storage.Path, policy, logger, force)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if processError != nil && previous != nil && !previous.MatchesCA(policy) {
		return fmt.Errorf("selected CA attempt failed; previous published materials retained; retry issue for selected CA: %w", processError)
	}
	snapshot, materialError := certificate.ReadNative(directory, policy, time.Now())
	if materialError != nil {
		return errors.Join(processError, fmt.Errorf("no valid native certificate after Lego: %w", materialError))
	}
	if processError != nil && snapshot.Metadata.Fingerprint == previousFingerprint {
		return processError
	}
	if err := store.Publish(snapshot, time.Now()); err != nil {
		return errors.Join(processError, err)
	}
	if processError != nil {
		logger.Warn("recovered valid certificate after Lego failure", zap.Error(processError))
	}
	logger.Info("certificate available", zap.String("fingerprint", snapshot.Metadata.Fingerprint),
		zap.Bool("changed", snapshot.Metadata.Fingerprint != previousFingerprint))
	return nil
}
