package manager

import (
	"context"
	"path/filepath"
	"time"

	"github.com/tuxsu/lego-docker/internal/storage"
)

func (manager *Manager) lockCertificate(ctx context.Context, name string) (context.Context, func() error, error) {
	ctx, cancel := context.WithTimeout(ctx, manager.configuration.Scheduler.Timeout)
	select {
	case manager.slots <- struct{}{}:
	case <-ctx.Done():
		cancel()
		return ctx, nil, ctx.Err()
	}
	finish := func() {
		<-manager.slots
		cancel()
	}
	if err := ctx.Err(); err != nil {
		finish()
		return ctx, nil, err
	}
	release, err := storage.Lock(ctx, filepath.Join(manager.configuration.Storage.Path, "locks", name+".lock"))
	if err != nil {
		finish()
		return ctx, nil, err
	}
	return ctx, func() error {
		defer finish()
		return release()
	}, nil
}

type Clock interface {
	Now() time.Time
	WaitUntil(context.Context, time.Time) error
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

func (systemClock) WaitUntil(ctx context.Context, at time.Time) error {
	timer := time.NewTimer(time.Until(at))
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
