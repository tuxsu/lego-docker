package manager

import (
	"context"
	"errors"
	"fmt"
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

type Manager struct {
	configuration *config.Config
	logger        *zap.Logger
	slots         chan struct{}
}

func New(configuration *config.Config, logger *zap.Logger) *Manager {
	configuration = configuration.Snapshot()
	if logger == nil {
		logger = zap.NewNop()
	}
	return &Manager{configuration: configuration, logger: logger.Named("manager"), slots: make(chan struct{}, max(1, configuration.Scheduler.Concurrency))}
}

func (manager *Manager) Issue(ctx context.Context, name string) error {
	return manager.issue(ctx, name, false)
}

func (manager *Manager) Once(ctx context.Context, name string) error {
	return manager.issue(ctx, name, true)
}

func (manager *Manager) issue(ctx context.Context, name string, checkRenewal bool) (result error) {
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
		err := manager.issueOne(ctx, policy, checkRenewal)
		if err != nil {
			failures = append(failures, fmt.Errorf("certificate %s: %w", policy.Name, err))
		}
	}
	if !found {
		return fmt.Errorf("unknown managed certificate name")
	}
	return errors.Join(failures...)
}

func (manager *Manager) issueOne(ctx context.Context, policy config.Certificate, checkRenewal bool) (result error) {
	operation := "issue"
	if checkRenewal {
		operation = "once"
	}
	ctx, _, finish := logging.Task(ctx, manager.logger, operation, policy.Name, manager.caLogFields(policy)...)
	defer finish(&result)
	return manager.operation(ctx, policy, "certificate", checkRenewal, func(ctx context.Context, previous *RetryState) error {
		if previous != nil {
			material := manager.nativeFingerprint(policy)
			if material != "" && (material != previous.Material || previous.Result == "unknown") {
				checkRenewal = false
			} else if material == "" && previous.Result == "unknown" {
				return permanent(fmt.Errorf("previous certificate attempt outcome is unknown; restore native materials before retry"))
			} else if _, daemon := ctx.Value(daemonRunKey{}).(daemonRun); daemon {
				checkRenewal = previous.CheckRenewal
			}
		}
		return manager.issueLocked(ctx, policy, checkRenewal)
	})
}

func (manager *Manager) caLogFields(policy config.Certificate) []zap.Field {
	var recorded *certificate.CAIdentity
	directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
	if metadata, err := certificate.NewStore(manager.configuration.Storage.Path, policy).Inspect(directory, time.Now()); err == nil &&
		metadata.SchemaVersion == 2 && metadata.CA.Name != "" {
		recorded = &metadata.CA
	}
	return []zap.Field{
		zap.Any("selected_ca", certificate.SelectedCA(policy)), zap.Any("recorded_ca", recorded),
		zap.String("remedy", "restore account or material backups; use issue for the selected CA; restart daemon after CA configuration changes"),
	}
}

func (manager *Manager) issueLocked(ctx context.Context, policy config.Certificate, checkRenewal bool) error {
	logger := logging.FromContext(ctx, manager.logger)
	directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
	store := certificate.NewStore(manager.configuration.Storage.Path, policy)
	_, recoveryError := store.Recover(directory, time.Now())
	if recoveryError == nil {
		if checkRenewal {
			return manager.renewLocked(ctx, policy, false)
		}
		logger.Info("certificate available", zap.Bool("reused", true))
		return nil
	}
	if errors.Is(recoveryError, certificate.ErrSchema) {
		return permanent(recoveryError)
	}
	_, nativeError := certificate.ReadNative(directory, policy, time.Now())
	if nativeError == nil {
		return recoveryError
	}
	if errors.Is(nativeError, os.ErrNotExist) {
		for _, suffix := range []string{".crt", ".key", ".issuer.crt", ".json"} {
			if _, err := os.Lstat(filepath.Join(directory, certificate.NativeName(policy.Name, policy.KeyType)+suffix)); !errors.Is(err, os.ErrNotExist) {
				return permanent(fmt.Errorf("native materials are incomplete; refusing automatic issuance"))
			}
		}
	}
	if nativeError != nil && !errors.Is(nativeError, os.ErrNotExist) && !errors.Is(nativeError, certificate.ErrPolicy) {
		return permanent(fmt.Errorf("native materials are invalid; recover before issuance: %w", nativeError))
	}
	resource := filepath.Join(directory, certificate.NativeName(policy.Name, policy.KeyType)+".json")
	if _, err := os.Lstat(resource); err == nil {
		var metadata map[string]any
		if err := storage.ReadJSON(resource, &metadata); err != nil {
			return permanent(fmt.Errorf("native resource is invalid; refusing automatic issuance: %w", err))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if errors.Is(nativeError, certificate.ErrPolicy) {
		existing, err := certificate.InspectNative(directory, policy, time.Now())
		if err != nil {
			return err
		}
		if err := lego.PrepareRenewal(directory, *existing); err != nil {
			return err
		}
	}
	return manager.runAndPublish(ctx, policy, false, "")
}

func (manager *Manager) Snapshot(ctx context.Context, name string) (snapshot *certificate.Snapshot, result error) {
	ctx, release, err := manager.ownPolicy(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { result = errors.Join(result, release()) }()
	for _, policy := range manager.configuration.Certificates {
		if policy.Name != name {
			continue
		}
		_, release, err := manager.lockCertificate(ctx, policy.Name)
		if err != nil {
			return nil, err
		}
		defer func() { result = errors.Join(result, release()) }()
		directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
		return certificate.NewStore(manager.configuration.Storage.Path, policy).Recover(directory, time.Now())
	}
	return nil, fmt.Errorf("unknown managed certificate name")
}
