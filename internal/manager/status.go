package manager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"lego-manager/internal/certificate"
	"lego-manager/internal/config"
	"lego-manager/internal/lego"
	"lego-manager/internal/storage"
)

type CertificateStatus struct {
	Name                 string     `json:"name"`
	Domains              []string   `json:"domains"`
	Server               string     `json:"server,omitempty"`
	KeyType              string     `json:"key_type,omitempty"`
	NotBefore            *time.Time `json:"not_before,omitempty"`
	NotAfter             *time.Time `json:"not_after,omitempty"`
	Fingerprint          string     `json:"fingerprint,omitempty"`
	State                string     `json:"state"`
	MatchesConfiguration bool       `json:"matches_configuration"`
	Deployment           struct {
		State string `json:"state"`
	} `json:"deployment"`
	Schedule struct {
		State string `json:"state"`
		Cron  string `json:"cron,omitempty"`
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
	status.Deployment.State = "unknown"
	if !manager.configuration.Docker.Enabled || len(policy.Deploy) == 0 {
		status.Deployment.State = "not_configured"
	}
	status.Schedule.Cron = policy.Cron
	if status.Schedule.Cron == "" {
		status.Schedule.Cron = manager.configuration.Scheduler.Cron
	}
	status.Schedule.State = "unknown"
	if status.Schedule.Cron == "" {
		status.Schedule.State = "not_configured"
	}
	ctx, cancel := context.WithTimeout(ctx, manager.configuration.Scheduler.Timeout)
	defer cancel()
	release, err := storage.Lock(ctx, filepath.Join(manager.configuration.Storage.Path, "locks", policy.Name+".lock"))
	if err != nil {
		return status, err
	}
	defer func() { result = errors.Join(result, release()) }()
	directory := filepath.Join(lego.NativePath(manager.configuration.Storage.Path, policy), "certificates")
	metadata, err := certificate.NewStore(manager.configuration.Storage.Path, policy).Inspect(directory, time.Now())
	if err != nil {
		status.State = "invalid"
		if err == os.ErrNotExist {
			status.State = "missing"
			return status, nil
		}
		if errors.Is(err, certificate.ErrSchema) {
			status.State = "unsupported_schema"
		}
		return status, err
	}
	status.Domains, status.Server, status.KeyType = metadata.Domains, metadata.Server, metadata.KeyType
	status.NotBefore, status.NotAfter, status.Fingerprint = &metadata.NotBefore, &metadata.NotAfter, metadata.Fingerprint
	domains := slices.Clone(policy.Domains)
	slices.Sort(domains)
	status.MatchesConfiguration = metadata.Server == policy.Server && metadata.KeyType == policy.KeyType && slices.Equal(domains, metadata.Domains)
	status.State = "available"
	switch {
	case time.Now().Before(metadata.NotBefore):
		status.State = "not_yet_valid"
	case !time.Now().Before(metadata.NotAfter):
		status.State = "expired"
	case !status.MatchesConfiguration:
		status.State = "configuration_mismatch"
	}
	return status, nil
}
