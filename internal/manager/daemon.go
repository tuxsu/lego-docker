package manager

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/logging"
)

func (manager *Manager) Daemon(ctx context.Context, name string, clock Clock) (result error) {
	if clock == nil {
		clock = systemClock{}
	}
	plans, err := manager.Plan(name, clock.Now())
	if err != nil {
		return err
	}
	if manager.configuration.Scheduler.Concurrency < 1 || manager.configuration.Scheduler.Timeout <= 0 {
		return permanent(fmt.Errorf("invalid scheduler limits"))
	}
	owned, release, err := manager.ownPolicy(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	ctx = owned
	defer func() { result = errors.Join(result, release()) }()
	for _, plan := range plans {
		if err := manager.saveSchedule(ctx, plan); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("initialize schedule: %w", err)
		}
	}
	defer manager.logger.Info("daemon stopped")
	defer manager.startDeploymentReconcile(context.WithValue(ctx, daemonRunKey{}, daemonRun{reconcile: true}), name)()
	var workers sync.WaitGroup
	failures := make(chan error, len(plans))
	for _, policy := range manager.configuration.Certificates {
		if name != "" && policy.Name != name {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		workers.Add(1)
		go func() {
			defer workers.Done()
			if err := manager.certificateLoop(ctx, policy, clock); err != nil {
				failures <- err
			}
		}()
	}
	manager.logger.Info("daemon started", zap.Int("certificates", len(plans)))
	workers.Wait()
	close(failures)
	for err := range failures {
		result = errors.Join(result, err)
	}
	return result
}

func (manager *Manager) certificateLoop(ctx context.Context, policy config.Certificate, clock Clock) error {
	run := daemonRun{clock: clock, trigger: clock.Now(), startup: true}
	manager.daemonTask(context.WithValue(ctx, daemonRunKey{}, run), policy.Name, manager.configuration.Scheduler.RunOnStart)
	for ctx.Err() == nil {
		plans, err := manager.Plan(policy.Name, clock.Now())
		if err != nil {
			manager.logger.Error("schedule failed", zap.String("certificate", policy.Name))
			return err
		}
		plan := plans[0]
		if err := manager.saveSchedule(ctx, plan); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			manager.logger.Error("save schedule failed", zap.String("certificate", policy.Name))
			return err
		}
		next, err := manager.nextRetry(ctx, policy, clock, plan.NextCheck)
		if err != nil {
			manager.logger.Error("read retry schedule failed", zap.String("certificate", policy.Name))
			return err
		}
		logging.CronLogger(manager.logger).Info("next check planned", "certificate", policy.Name,
			"operation", "schedule", "next_check", plan.NextCheck, "next_wake", next)
		if err := clock.WaitUntil(ctx, next); err != nil || ctx.Err() != nil {
			return nil
		}
		if clock.Now().Before(next) {
			continue
		}
		run = daemonRun{clock: clock, trigger: next, retryOnly: clock.Now().Before(plan.NextCheck)}
		manager.daemonTask(context.WithValue(ctx, daemonRunKey{}, run), policy.Name, true)
	}
	return nil
}

type taskResult struct {
	checked     time.Time
	certificate error
	deployment  error
}

func (manager *Manager) daemonTask(ctx context.Context, name string, checkRenewal bool) (result taskResult) {
	ctx, cancel := context.WithTimeout(ctx, manager.configuration.Scheduler.Timeout)
	defer cancel()
	result.checked = operationNow(ctx)
	result.deployment = fmt.Errorf("deployment not attempted")
	phase := "certificate"
	logger := manager.logger
	var finish func(*error)
	defer func() {
		if finish != nil {
			err := errors.Join(result.certificate, result.deployment)
			finish(&err)
		}
	}()
	defer func() {
		if recover() != nil {
			err := fmt.Errorf("task panicked")
			if phase == "certificate" {
				result.certificate = err
			} else {
				result.deployment = err
			}
			logger.Error("task panicked", zap.String("certificate", name), zap.String("phase", phase))
		}
	}()
	ctx, logger, finish = logging.Task(ctx, logger, "daemon", name)
	if ctx.Err() != nil {
		result.certificate = ctx.Err()
		return result
	}
	certificatePhase, deploymentPhase, err := manager.taskPhases(ctx, name)
	if err != nil {
		result.certificate = err
		return result
	}
	result.deployment = nil
	if certificatePhase && checkRenewal {
		result.certificate = manager.Once(ctx, name)
	} else if certificatePhase {
		result.certificate = manager.Issue(ctx, name)
	}
	if certificatePhase && result.certificate == nil {
		deploymentPhase = true
		if run, ok := ctx.Value(daemonRunKey{}).(daemonRun); ok {
			run.retryOnly = false
			ctx = context.WithValue(ctx, daemonRunKey{}, run)
		}
	}
	phase = "deployment"
	if deploymentPhase && ctx.Err() == nil {
		result.deployment = manager.Deploy(ctx, name, false)
	} else if deploymentPhase {
		result.deployment = ctx.Err()
	}
	if err := errors.Join(result.certificate, result.deployment); err != nil {
		logger.Error("daemon task failed", zap.String("certificate", name),
			zap.Bool("certificate_failed", result.certificate != nil), zap.Bool("deployment_failed", result.deployment != nil), zap.Error(err))
	}
	return result
}
