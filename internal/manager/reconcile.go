package manager

import (
	"context"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/docker"
)

func (manager *Manager) startDeploymentReconcile(ctx context.Context, name string) func() {
	hasTargets := false
	for _, policy := range manager.configuration.Certificates {
		hasTargets = hasTargets || (name == "" || policy.Name == name) && len(policy.Deploy) != 0
	}
	if !manager.configuration.Docker.Enabled || !hasTargets || ctx.Err() != nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	pending := make(chan struct{}, 1)
	notify := func() {
		if ctx.Err() != nil {
			return
		}
		select {
		case pending <- struct{}{}:
		default:
		}
	}
	var workers sync.WaitGroup
	workers.Go(func() {
		periodic := time.NewTicker(manager.configuration.Docker.ReconcileInterval)
		defer periodic.Stop()
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
				return
			case <-periodic.C:
			case <-pending:
			}
			batch := time.NewTimer(50 * time.Millisecond)
			select {
			case <-ctx.Done():
				batch.Stop()
				return
			case <-batch.C:
			}
			select {
			case <-pending:
			default:
			}
			if ctx.Err() != nil {
				return
			}
			if err := manager.Deploy(ctx, name, false); err != nil && ctx.Err() == nil {
				manager.logger.Warn("deployment reconcile failed", zap.String("operation", "deploy"), zap.String("status", "failed"), zap.Error(err))
			}
		}
	})
	if manager.configuration.Docker.WatchEvents {
		workers.Go(func() {
			settings := manager.configuration.Docker
			adapter, err := docker.New(settings.Host, settings.APITimeout, settings.ExecTimeout, manager.logger.Named("docker"))
			if err != nil {
				manager.logger.Warn("initialize event listener failed", zap.String("operation", "deploy"), zap.String("status", "failed"), zap.Error(err))
				return
			}
			defer adapter.Close()
			_ = adapter.Watch(ctx, notify, settings.ReconnectInterval)
		})
	}
	return func() {
		cancel()
		workers.Wait()
	}
}
