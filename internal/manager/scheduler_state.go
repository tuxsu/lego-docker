package manager

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"lego-manager/internal/config"
	"lego-manager/internal/storage"
)

var ErrPermanent = errors.New("permanent manager failure")

func permanent(err error) error {
	return errors.Join(ErrPermanent, err)
}

type RetryState struct {
	Key            string     `json:"key"`
	Attempts       uint64     `json:"attempts"`
	Result         string     `json:"result"`
	Classification string     `json:"classification"`
	LastAttempt    *time.Time `json:"last_attempt"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
	NextRetry      *time.Time `json:"next_retry,omitempty"`
	Material       string     `json:"material,omitempty"`
	CheckRenewal   bool       `json:"check_renewal,omitempty"`
}

type SchedulerState struct {
	SchemaVersion    int         `json:"schema_version"`
	Cron             string      `json:"cron"`
	Timezone         string      `json:"timezone"`
	NextCheck        time.Time   `json:"next_check"`
	LastCheck        time.Time   `json:"last_check,omitempty"`
	Certificate      string      `json:"certificate"`
	Deployment       string      `json:"deployment"`
	CertificateRetry *RetryState `json:"certificate_retry,omitempty"`
	DeploymentRetry  *RetryState `json:"deployment_retry,omitempty"`
}

func readScheduler(path string) (SchedulerState, error) {
	state := SchedulerState{SchemaVersion: 1, Certificate: "unknown", Deployment: "unknown"}
	var envelope struct {
		Version int `json:"schema_version"`
	}
	if err := storage.ReadJSON(path, &envelope); errors.Is(err, os.ErrNotExist) {
		return state, nil
	} else if err != nil {
		return state, permanent(err)
	}
	if envelope.Version != 1 {
		return state, permanent(fmt.Errorf("unsupported scheduler state schema"))
	}
	err := storage.ReadJSON(path, &state)
	if err != nil {
		return state, permanent(err)
	}
	for _, retry := range []*RetryState{state.CertificateRetry, state.DeploymentRetry} {
		if retry == nil {
			continue
		}
		_, keyError := hex.DecodeString(retry.Key)
		if len(retry.Key) != 64 || keyError != nil || retry.Attempts == 0 || retry.LastAttempt == nil || retry.LastAttempt.IsZero() ||
			(retry.Result != "success" && retry.Result != "failed" && retry.Result != "unknown") ||
			(retry.FinishedAt != nil && retry.FinishedAt.Before(*retry.LastAttempt)) ||
			(retry.Result == "unknown" && (retry.Classification != "interrupted" || retry.FinishedAt != nil)) ||
			(retry.Result == "success" && (retry.Classification != "" || retry.FinishedAt == nil)) ||
			(retry.Result == "failed" && (retry.FinishedAt == nil ||
				retry.Classification != "transient" && retry.Classification != "permanent" && retry.Classification != "disabled" && retry.Classification != "exhausted")) ||
			(retry.NextRetry != nil && (!retry.NextRetry.After(*retry.LastAttempt) ||
				retry.Classification != "transient" && retry.Classification != "interrupted")) {
			return state, permanent(fmt.Errorf("invalid scheduler retry state"))
		}
	}
	return state, nil
}

func (manager *Manager) saveSchedule(ctx context.Context, plan Schedule) (failure error) {
	_, release, err := manager.lockCertificate(ctx, plan.Name)
	if err != nil {
		return err
	}
	defer func() { failure = errors.Join(failure, release()) }()
	path := filepath.Join(manager.configuration.Storage.Path, "state", plan.Name, "scheduler.json")
	state, err := readScheduler(path)
	if err != nil {
		return err
	}
	state.Cron, state.Timezone, state.NextCheck = plan.Cron, plan.Timezone, plan.NextCheck
	return storage.WriteJSON(path, state)
}

func (manager *Manager) nextRetry(ctx context.Context, policy config.Certificate, clock Clock, next time.Time) (time.Time, error) {
	_, release, err := manager.lockCertificate(ctx, policy.Name)
	if err != nil {
		return next, err
	}
	defer release()
	state, err := readScheduler(filepath.Join(manager.configuration.Storage.Path, "state", policy.Name, "scheduler.json"))
	if err != nil {
		return next, err
	}
	for phase, retry := range map[string]*RetryState{"certificate": state.CertificateRetry, "deployment": state.DeploymentRetry} {
		if !manager.retryPending(retry) {
			continue
		}
		if phase == "deployment" && (!manager.configuration.Docker.Enabled || len(policy.Deploy) == 0) {
			continue
		}
		if retry.Key != manager.retryKey(policy, phase) {
			continue
		}
		due := *retry.NextRetry
		if due.Before(clock.Now()) {
			due = clock.Now()
		}
		if due.Before(next) {
			next = due
		}
	}
	return next, nil
}
