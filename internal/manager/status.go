package manager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/deploy"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/storage"
)

type CertificateStatus struct {
	Name                 string                  `json:"name"`
	Domains              []string                `json:"domains"`
	Server               string                  `json:"server,omitempty"`
	KeyType              string                  `json:"key_type,omitempty"`
	NotBefore            *time.Time              `json:"not_before,omitempty"`
	NotAfter             *time.Time              `json:"not_after,omitempty"`
	Fingerprint          string                  `json:"fingerprint,omitempty"`
	State                string                  `json:"state"`
	MatchesConfiguration bool                    `json:"matches_configuration"`
	SelectedCA           certificate.CAIdentity  `json:"selected_ca"`
	RecordedCA           *certificate.CAIdentity `json:"recorded_ca"`
	CAMatch              string                  `json:"ca_match"`
	Deployment           struct {
		State        string          `json:"state"`
		PausedReason string          `json:"paused_reason,omitempty"`
		Records      []deploy.Record `json:"records,omitempty"`
	} `json:"deployment"`
	Schedule struct {
		State     string          `json:"state"`
		Cron      string          `json:"cron,omitempty"`
		Timezone  string          `json:"timezone,omitempty"`
		NextCheck *time.Time      `json:"next_check,omitempty"`
		NextRetry *time.Time      `json:"next_retry,omitempty"`
		Last      *SchedulerState `json:"last,omitempty"`
	} `json:"schedule"`
}

func (manager *Manager) Status(ctx context.Context, name string) ([]CertificateStatus, error) {
	statuses := make([]CertificateStatus, 0)
	found := name == ""
	var failures []error
	for _, policy := range manager.configuration.Certificates {
		if name != "" && name != policy.Name {
			continue
		}
		found = true
		status, err := manager.statusOne(ctx, policy)
		statuses = append(statuses, status)
		if err != nil {
			failures = append(failures, fmt.Errorf("certificate %s: %w", policy.Name, err))
		}
	}
	if !found {
		return nil, fmt.Errorf("unknown managed certificate name")
	}
	return statuses, errors.Join(failures...)
}

func (manager *Manager) statusOne(ctx context.Context, policy config.Certificate) (status CertificateStatus, result error) {
	status.Name, status.State = policy.Name, "unknown"
	status.SelectedCA, status.CAMatch = certificate.SelectedCA(policy), "unknown"
	status.Deployment.State = "unknown"
	if !manager.configuration.Docker.Enabled || len(policy.Deploy) == 0 {
		status.Deployment.State = "not_configured"
	}
	plans, planError := manager.Plan(policy.Name, time.Now())
	status.Schedule.State = "invalid"
	if planError == nil {
		plan := plans[0]
		status.Schedule.State, status.Schedule.Cron, status.Schedule.Timezone = "scheduled", plan.Cron, plan.Timezone
		status.Schedule.NextCheck = &plan.NextCheck
	}
	_, release, err := manager.lockCertificate(ctx, policy.Name)
	if err != nil {
		return status, err
	}
	defer func() { result = errors.Join(result, planError, release()) }()
	stateDirectory := filepath.Join(manager.configuration.Storage.Path, "state", policy.Name)
	if err := manager.inspectSchedule(stateDirectory, policy, &status); err != nil {
		result = errors.Join(result, err)
	}
	if err := manager.inspectDeployments(stateDirectory, &status); err != nil {
		result = errors.Join(result, err)
	}
	directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
	metadata, err := certificate.NewStore(manager.configuration.Storage.Path, policy).Inspect(directory, time.Now())
	if err != nil {
		status.State = "invalid"
		if err == os.ErrNotExist {
			status.State = "missing"
			status.CAMatch = "missing"
			status.pauseDeployment("materials missing; use issue for the selected CA")
			return status, result
		}
		if errors.Is(err, certificate.ErrSchema) {
			status.State = "unsupported_schema"
		}
		status.pauseDeployment("materials cannot be validated; restore their backup")
		return status, errors.Join(result, err)
	}
	status.Domains, status.Server, status.KeyType = metadata.Domains, metadata.Server, metadata.KeyType
	status.NotBefore, status.NotAfter, status.Fingerprint = &metadata.NotBefore, &metadata.NotAfter, metadata.Fingerprint
	if metadata.SchemaVersion == 2 && metadata.CA.Name != "" {
		status.RecordedCA = &metadata.CA
		status.CAMatch = "mismatch"
		if metadata.MatchesCA(policy) {
			status.CAMatch = "match"
		}
	}
	status.MatchesConfiguration = metadata.MatchesPolicy(policy)
	status.State = "available"
	switch {
	case time.Now().Before(metadata.NotBefore):
		status.State = "not_yet_valid"
	case !time.Now().Before(metadata.NotAfter):
		status.State = "expired"
	case !status.MatchesConfiguration:
		status.State = "configuration_mismatch"
	}
	if status.CAMatch == "unknown" {
		status.State = "provenance_unknown"
		status.pauseDeployment("recorded CA is unknown; use issue for the selected CA")
	} else if status.CAMatch == "mismatch" {
		status.pauseDeployment("recorded CA differs from selected CA; use issue for the selected CA")
	} else if status.State != "available" {
		status.pauseDeployment("materials do not satisfy current policy; use issue or restore valid materials")
	}
	return status, result
}

func (status *CertificateStatus) pauseDeployment(reason string) {
	if status.Deployment.State != "not_configured" {
		status.Deployment.State, status.Deployment.PausedReason = "paused", reason
	}
}

func (manager *Manager) inspectSchedule(directory string, policy config.Certificate, status *CertificateStatus) error {
	path := filepath.Join(directory, "scheduler.json")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	state, err := readScheduler(path)
	if err != nil {
		status.Schedule.State = "invalid"
		return err
	}
	status.Schedule.Last = &state
	for phase, retry := range map[string]*RetryState{"certificate": state.CertificateRetry, "deployment": state.DeploymentRetry} {
		if !manager.retryEligible(policy, phase, retry) {
			continue
		}
		if status.Schedule.NextRetry == nil || retry.NextRetry.Before(*status.Schedule.NextRetry) {
			status.Schedule.NextRetry = retry.NextRetry
		}
	}
	return nil
}

func (manager *Manager) inspectDeployments(directory string, status *CertificateStatus) error {
	if status.Deployment.State == "not_configured" {
		return nil
	}
	path := filepath.Join(directory, "deployments.json")
	var envelope struct {
		Version int `json:"version"`
	}
	if err := storage.ReadJSON(path, &envelope); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		status.Deployment.State = "invalid"
		return err
	}
	if envelope.Version != 1 {
		status.Deployment.State = "unsupported_schema"
		return fmt.Errorf("unsupported deployment state schema")
	}
	var state deploy.State
	if err := storage.ReadJSON(path, &state); err != nil {
		status.Deployment.State = "invalid"
		return err
	}
	status.Deployment.Records = state.Records
	priority := map[string]int{"unknown": 0, "success": 1, "pending": 2, "failed": 3, "uncertain": 4}
	for _, record := range state.Records {
		rank, valid := priority[record.Status]
		if !valid {
			status.Deployment.State = "invalid"
			return fmt.Errorf("invalid deployment record status")
		}
		if rank > priority[status.Deployment.State] {
			status.Deployment.State = record.Status
		}
	}
	return nil
}
