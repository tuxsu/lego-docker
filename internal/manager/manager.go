package manager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"go.uber.org/zap"

	"lego-manager/internal/certificate"
	"lego-manager/internal/config"
	"lego-manager/internal/lego"
	"lego-manager/internal/storage"
)

type Manager struct {
	configuration *config.Config
	logger        *zap.Logger
	slots         chan struct{}
}

func New(configuration *config.Config, logger *zap.Logger) *Manager {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &Manager{configuration: configuration, logger: logger.Named("manager"), slots: make(chan struct{}, max(1, configuration.Scheduler.Concurrency))}
}

func (manager *Manager) Issue(ctx context.Context, name string) error {
	found := name == ""
	var failures []error
	for _, policy := range manager.configuration.Certificates {
		if name != "" && policy.Name != name {
			continue
		}
		found = true
		err := manager.issueOne(ctx, policy)
		if err != nil {
			failures = append(failures, fmt.Errorf("certificate %s: %w", policy.Name, err))
		}
	}
	if !found {
		return fmt.Errorf("unknown managed certificate name")
	}
	return errors.Join(failures...)
}

func (manager *Manager) issueOne(ctx context.Context, policy config.Certificate) (result error) {
	ctx, cancel := context.WithTimeout(ctx, manager.configuration.Scheduler.Timeout)
	defer cancel()
	release, err := storage.Lock(ctx, filepath.Join(manager.configuration.Storage.Path, "locks", policy.Name+".lock"))
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, release()) }()
	directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
	store := certificate.NewStore(manager.configuration.Storage.Path, policy)
	_, recoveryError := store.Recover(directory, time.Now())
	if recoveryError == nil {
		manager.logger.Info("certificate available", zap.String("certificate", policy.Name), zap.Bool("reused", true))
		return nil
	}
	if errors.Is(recoveryError, certificate.ErrSchema) {
		return recoveryError
	}
	_, nativeError := certificate.ReadNative(directory, policy, time.Now())
	if nativeError == nil {
		return recoveryError
	}
	if errors.Is(nativeError, os.ErrNotExist) {
		for _, suffix := range []string{".crt", ".key", ".issuer.crt", ".json"} {
			if _, err := os.Lstat(filepath.Join(directory, policy.Name+suffix)); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("native materials are incomplete; refusing automatic issuance")
			}
		}
	}
	if nativeError != nil && !errors.Is(nativeError, os.ErrNotExist) && !errors.Is(nativeError, certificate.ErrPolicy) {
		return fmt.Errorf("native materials are invalid; recover before issuance: %w", nativeError)
	}
	resource := filepath.Join(directory, policy.Name+".json")
	if _, err := os.Lstat(resource); err == nil {
		var metadata map[string]any
		if err := storage.ReadJSON(resource, &metadata); err != nil {
			return fmt.Errorf("native resource is invalid; refusing automatic issuance: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	logger := manager.logger.With(zap.String("certificate", policy.Name), zap.String("operation", "issue"))
	processError := lego.Run(ctx, manager.configuration.Lego.Binary, manager.configuration.Storage.Path, policy, logger)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	snapshot, materialError := certificate.ReadNative(directory, policy, time.Now())
	if materialError != nil {
		return errors.Join(processError, fmt.Errorf("no valid native certificate after Lego: %w", materialError))
	}
	if err := store.Publish(snapshot, time.Now()); err != nil {
		return errors.Join(processError, err)
	}
	if processError != nil {
		logger.Warn("recovered valid certificate after Lego failure", zap.Error(processError))
	}
	logger.Info("certificate available", zap.String("fingerprint", snapshot.Metadata.Fingerprint), zap.Bool("reused", false))
	return nil
}

func (manager *Manager) Snapshot(ctx context.Context, name string) (snapshot *certificate.Snapshot, result error) {
	for _, policy := range manager.configuration.Certificates {
		if policy.Name != name {
			continue
		}
		release, err := storage.Lock(ctx, filepath.Join(manager.configuration.Storage.Path, "locks", policy.Name+".lock"))
		if err != nil {
			return nil, err
		}
		defer func() { result = errors.Join(result, release()) }()
		directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
		return certificate.NewStore(manager.configuration.Storage.Path, policy).Recover(directory, time.Now())
	}
	return nil, fmt.Errorf("unknown managed certificate name")
}
