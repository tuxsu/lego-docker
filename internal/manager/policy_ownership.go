package manager

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/storage"
)

type policyOwnershipKey struct{}

type activePolicy struct {
	SchemaVersion int                               `json:"schema_version"`
	Certificates  map[string]certificate.CAIdentity `json:"certificates"`
}

func (manager *Manager) ownPolicy(ctx context.Context) (owned context.Context, release func() error, result error) {
	if ctx.Value(policyOwnershipKey{}) == manager {
		return ctx, func() error { return nil }, nil
	}
	root := manager.configuration.Storage.Path
	admit, err := storage.Lock(ctx, filepath.Join(root, "locks", "ca-policy-admission.lock"))
	if err != nil {
		return nil, nil, err
	}
	var lock *flock.Flock
	defer func() {
		result = errors.Join(result, admit())
		if result != nil && lock != nil {
			result = errors.Join(result, lock.Close())
		}
	}()
	path := filepath.Join(root, "locks", "ca-policy.lock")
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return nil, nil, permanent(fmt.Errorf("CA policy ownership lock must be a regular file"))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	lock = flock.New(path, flock.SetPermissions(0600))
	inactive, err := lock.TryLock()
	if err != nil {
		return nil, nil, err
	}
	path = filepath.Join(root, "state", "ca-policy.json")
	var existing activePolicy
	if err := storage.ReadJSON(path, &existing); err != nil {
		if !inactive || !errors.Is(err, os.ErrNotExist) {
			return nil, nil, permanent(fmt.Errorf("CA policy ownership record is unavailable or invalid; preserve it and recover before restarting: %w", err))
		}
	} else {
		if existing.SchemaVersion != 1 || len(existing.Certificates) == 0 {
			return nil, nil, permanent(fmt.Errorf("unsupported CA policy ownership record; preserve it and recover before restarting"))
		}
		for name, identity := range existing.Certificates {
			if name == "" || identity.Name == "" || identity.Server == "" || identity.Email == "" {
				return nil, nil, permanent(fmt.Errorf("invalid CA policy ownership identity; preserve it and recover before restarting"))
			}
		}
	}
	requested := activePolicy{SchemaVersion: 1, Certificates: make(map[string]certificate.CAIdentity)}
	for _, policy := range manager.configuration.Certificates {
		requested.Certificates[policy.Name] = certificate.SelectedCA(policy)
	}
	if inactive {
		if err := storage.WriteJSON(path, requested); err != nil {
			return nil, nil, err
		}
		if err := lock.Unlock(); err != nil {
			return nil, nil, err
		}
	} else if !maps.Equal(existing.Certificates, requested.Certificates) {
		return nil, nil, permanent(fmt.Errorf("CA policy conflicts with an active task or daemon; stop active tasks and restart the daemon with the intended configuration"))
	}
	locked, err := lock.TryRLockContext(ctx, 25*time.Millisecond)
	if err != nil || !locked {
		if err == nil {
			err = ctx.Err()
		}
		return nil, nil, err
	}
	return context.WithValue(ctx, policyOwnershipKey{}, manager), lock.Close, nil
}
