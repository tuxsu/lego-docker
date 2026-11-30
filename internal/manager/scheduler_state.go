package manager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"lego-manager/internal/storage"
)

type SchedulerState struct {
	SchemaVersion int       `json:"schema_version"`
	Cron          string    `json:"cron"`
	Timezone      string    `json:"timezone"`
	NextCheck     time.Time `json:"next_check"`
	LastCheck     time.Time `json:"last_check,omitempty"`
	Certificate   string    `json:"certificate"`
	Deployment    string    `json:"deployment"`
}

func readScheduler(path string) (SchedulerState, error) {
	state := SchedulerState{SchemaVersion: 1}
	var envelope struct {
		Version int `json:"schema_version"`
	}
	if err := storage.ReadJSON(path, &envelope); errors.Is(err, os.ErrNotExist) {
		return state, nil
	} else if err != nil {
		return state, err
	}
	if envelope.Version != 1 {
		return state, fmt.Errorf("unsupported scheduler state schema")
	}
	err := storage.ReadJSON(path, &state)
	return state, err
}

func (manager *Manager) saveSchedule(ctx context.Context, plan Schedule, result *taskResult) (failure error) {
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
	if result != nil {
		state.LastCheck = result.checked
		state.Certificate, state.Deployment = "success", "success"
		if result.certificate != nil {
			state.Certificate = "failed"
		}
		if result.deployment != nil {
			state.Deployment = "failed"
		}
	}
	return storage.WriteJSON(path, state)
}
