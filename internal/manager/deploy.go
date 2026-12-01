package manager

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/deploy"
	"github.com/tuxsu/lego-docker/internal/docker"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/logging"
)

func (manager *Manager) Deploy(ctx context.Context, name string, force bool) (result error) {
	found := name == ""
	hasTargets := false
	for _, policy := range manager.configuration.Certificates {
		found = found || policy.Name == name
		hasTargets = hasTargets || (name == "" || policy.Name == name) && len(policy.Deploy) != 0
	}
	if !found {
		return fmt.Errorf("unknown managed certificate name")
	}
	ctx, release, err := manager.ownPolicy(ctx)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, release()) }()
	if !manager.configuration.Docker.Enabled || !hasTargets {
		return nil
	}
	var failures []error
	for _, policy := range manager.configuration.Certificates {
		if name != "" && policy.Name != name || len(policy.Deploy) == 0 {
			continue
		}
		if err := manager.deployOne(ctx, policy, force); err != nil {
			failures = append(failures, &deploy.Error{Message: "certificate " + policy.Name + " deployment failed", Cause: err})
		}
	}
	return errors.Join(failures...)
}

func (manager *Manager) deployOne(ctx context.Context, policy config.Certificate, force bool) (result error) {
	ctx, _, finish := logging.Task(ctx, manager.logger, "deploy", policy.Name, manager.caLogFields(policy)...)
	defer finish(&result)
	return manager.operation(ctx, policy, "deployment", false, func(ctx context.Context, _ *RetryState) (result error) {
		return manager.deployLocked(ctx, policy, force)
	})
}

func (manager *Manager) deployLocked(ctx context.Context, policy config.Certificate, force bool) (result error) {
	logger := logging.FromContext(ctx, manager.logger)
	stateDirectory := filepath.Join(manager.configuration.Storage.Path, "state", policy.Name)
	if err := manager.inspectDeployments(stateDirectory, &CertificateStatus{}); err != nil {
		return permanent(err)
	}
	directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
	store := certificate.NewStore(manager.configuration.Storage.Path, policy)
	metadata, err := store.Inspect(directory, time.Now())
	if err != nil {
		logger.Warn("deployment paused", zap.String("reason", "validated materials unavailable"),
			zap.String("remedy", "use issue for the selected CA or restore material backup"))
		return permanent(fmt.Errorf("deployment paused: validated materials unavailable; use issue or restore backup: %w", errors.Join(certificate.ErrPolicy, err)))
	}
	if !metadata.MatchesPolicy(policy) {
		logger.Warn("deployment paused", zap.String("reason", "recorded CA or materials differ from current policy"),
			zap.String("remedy", "use issue for the selected CA"))
		return permanent(fmt.Errorf("deployment paused: recorded CA or materials differ from current policy; use issue for selected CA: %w", certificate.ErrPolicy))
	}
	snapshot, err := store.Recover(directory, time.Now())
	if err != nil {
		if errors.Is(err, certificate.ErrSchema) {
			return permanent(err)
		}
		return err
	}
	adapter, err := docker.New(manager.configuration.Docker.Host, manager.configuration.Docker.APITimeout,
		manager.configuration.Docker.ExecTimeout, logger.Named("docker"))
	if err != nil {
		return permanent(&deploy.Error{Message: "initialize deployment Docker client failed", Cause: err})
	}
	defer func() { result = errors.Join(result, adapter.Close()) }()
	if force {
		return deploy.ApplyForced(ctx, adapter, manager.configuration.Storage.Path, policy, snapshot, logger)
	}
	return deploy.Apply(ctx, adapter, manager.configuration.Storage.Path, policy, snapshot, logger)
}
