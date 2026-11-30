package manager

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"lego-manager/internal/certificate"
	"lego-manager/internal/config"
	"lego-manager/internal/deploy"
	"lego-manager/internal/docker"
	"lego-manager/internal/lego"
	"lego-manager/internal/logging"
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
	ctx, _, finish := logging.Task(ctx, manager.logger, "deploy", policy.Name)
	defer finish(&result)
	return manager.operation(ctx, policy, "deployment", false, func(ctx context.Context, _ *RetryState) (result error) {
		adapter, err := docker.New(manager.configuration.Docker.Host, manager.configuration.Docker.APITimeout,
			manager.configuration.Docker.ExecTimeout, logging.FromContext(ctx, manager.logger).Named("docker"))
		if err != nil {
			return permanent(&deploy.Error{Message: "initialize deployment Docker client failed", Cause: err})
		}
		defer func() { result = errors.Join(result, adapter.Close()) }()
		return manager.deployLocked(ctx, adapter, policy, force)
	})
}

func (manager *Manager) deployLocked(ctx context.Context, adapter *docker.Client, policy config.Certificate, force bool) error {
	logger := logging.FromContext(ctx, manager.logger)
	stateDirectory := filepath.Join(manager.configuration.Storage.Path, "state", policy.Name)
	if err := manager.inspectDeployments(stateDirectory, &CertificateStatus{}); err != nil {
		return permanent(err)
	}
	directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
	snapshot, err := certificate.NewStore(manager.configuration.Storage.Path, policy).Recover(directory, time.Now())
	if err != nil {
		if errors.Is(err, certificate.ErrSchema) {
			return permanent(err)
		}
		return err
	}
	if force {
		return deploy.ApplyForced(ctx, adapter, manager.configuration.Storage.Path, policy, snapshot, logger)
	}
	return deploy.Apply(ctx, adapter, manager.configuration.Storage.Path, policy, snapshot, logger)
}
