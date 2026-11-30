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
	"lego-manager/internal/storage"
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
	if !manager.configuration.Docker.Enabled || !hasTargets {
		return nil
	}
	adapter, err := docker.New(manager.configuration.Docker.Host, manager.configuration.Docker.APITimeout,
		manager.configuration.Docker.ExecTimeout, manager.logger.Named("docker"))
	if err != nil {
		return &deploy.Error{Message: "initialize deployment Docker client failed", Cause: err}
	}
	defer func() { result = errors.Join(result, adapter.Close()) }()
	var failures []error
	for _, policy := range manager.configuration.Certificates {
		if name != "" && policy.Name != name || len(policy.Deploy) == 0 {
			continue
		}
		if err := manager.deployOne(ctx, adapter, policy, force); err != nil {
			failures = append(failures, &deploy.Error{Message: "certificate " + policy.Name + " deployment failed", Cause: err})
		}
	}
	return errors.Join(failures...)
}

func (manager *Manager) deployOne(ctx context.Context, adapter *docker.Client, policy config.Certificate, force bool) (result error) {
	ctx, cancel := context.WithTimeout(ctx, manager.configuration.Scheduler.Timeout)
	defer cancel()
	select {
	case manager.slots <- struct{}{}:
		defer func() { <-manager.slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	release, err := storage.Lock(ctx, filepath.Join(manager.configuration.Storage.Path, "locks", policy.Name+".lock"))
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, release()) }()
	directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
	snapshot, err := certificate.NewStore(manager.configuration.Storage.Path, policy).Recover(directory, time.Now())
	if err != nil {
		return err
	}
	if force {
		return deploy.ApplyForced(ctx, adapter, manager.configuration.Storage.Path, policy, snapshot, manager.logger)
	}
	return deploy.Apply(ctx, adapter, manager.configuration.Storage.Path, policy, snapshot, manager.logger)
}
