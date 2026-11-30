package manager

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"lego-manager/internal/config"
	"lego-manager/internal/logging"
)

func (manager *Manager) Daemon(ctx context.Context, name string, clock Clock) error {
	if clock == nil {
		clock = systemClock{}
	}
	plans, err := manager.Plan(name, clock.Now())
	if err != nil {
		return err
	}
	if manager.configuration.Scheduler.Concurrency < 1 || manager.configuration.Scheduler.Timeout <= 0 {
		return fmt.Errorf("invalid scheduler limits")
	}
	for _, plan := range plans {
		if err := manager.saveSchedule(ctx, plan, nil); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("initialize schedule: %w", err)
		}
	}
	defer manager.startDeploymentReconcile(ctx, name)()
	var workers sync.WaitGroup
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
			manager.certificateLoop(ctx, policy, clock)
		}()
	}
	manager.logger.Info("daemon started", zap.Int("certificates", len(plans)))
	workers.Wait()
	manager.logger.Info("daemon stopped")
	return nil
}

func (manager *Manager) certificateLoop(ctx context.Context, policy config.Certificate, clock Clock) {
	result := manager.daemonTask(ctx, policy.Name, manager.configuration.Scheduler.RunOnStart)
	for ctx.Err() == nil {
		plans, err := manager.Plan(policy.Name, clock.Now())
		if err != nil {
			manager.logger.Error("schedule failed", zap.String("certificate", policy.Name), zap.Error(err))
			return
		}
		plan := plans[0]
		if err := manager.saveSchedule(ctx, plan, &result); err != nil {
			if ctx.Err() != nil {
				return
			}
			manager.logger.Error("save schedule failed", zap.String("certificate", policy.Name), zap.Error(err))
		}
		logging.CronLogger(manager.logger).Info("next check planned", "certificate", policy.Name,
			"operation", "schedule", "next_check", plan.NextCheck)
		if err := clock.WaitUntil(ctx, plan.NextCheck); err != nil || ctx.Err() != nil {
			return
		}
		result = manager.daemonTask(ctx, policy.Name, true)
	}
}

type taskResult struct {
	checked     time.Time
	certificate error
	deployment  error
}

func (manager *Manager) daemonTask(ctx context.Context, name string, checkRenewal bool) (result taskResult) {
	ctx, cancel := context.WithTimeout(ctx, manager.configuration.Scheduler.Timeout)
	defer cancel()
	result.checked = time.Now()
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
	if checkRenewal {
		result.certificate = manager.Once(ctx, name)
	} else {
		result.certificate = manager.Issue(ctx, name)
	}
	phase = "deployment"
	if ctx.Err() == nil {
		result.deployment = manager.Deploy(ctx, name, false)
	} else {
		result.deployment = ctx.Err()
	}
	if err := errors.Join(result.certificate, result.deployment); err != nil {
		logger.Error("daemon task failed", zap.String("certificate", name),
			zap.Bool("certificate_failed", result.certificate != nil), zap.Bool("deployment_failed", result.deployment != nil), zap.Error(err))
	}
	return result
}
