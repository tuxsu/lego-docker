package deploy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/docker"
	"github.com/tuxsu/lego-docker/internal/storage"
)

type Record struct {
	Target          string    `json:"target"`
	Container       string    `json:"container,omitempty"`
	StartedAt       string    `json:"started_at,omitempty"`
	Fingerprint     string    `json:"fingerprint"`
	RuleFingerprint string    `json:"rule_fingerprint"`
	Status          string    `json:"status"`
	Attempts        int       `json:"attempts"`
	AttemptedAt     time.Time `json:"attempted_at"`
	DeployedAt      time.Time `json:"deployed_at,omitempty"`
	Error           string    `json:"error,omitempty"`
}

type State struct {
	Version int      `json:"version"`
	Records []Record `json:"records"`
}

var ErrSchema = errors.New("unsupported deployment state schema")

func ReadState(directory string) (State, error) {
	filename := filepath.Join(directory, "deployments.json")
	var envelope struct {
		Version int             `json:"version"`
		Records json.RawMessage `json:"records"`
	}
	if err := storage.ReadJSON(filename, &envelope); errors.Is(err, os.ErrNotExist) {
		return State{}, nil
	} else if err != nil {
		return State{}, err
	}
	if envelope.Version != 1 {
		return State{}, ErrSchema
	}
	state := State{Version: envelope.Version}
	if len(envelope.Records) != 0 {
		if err := json.Unmarshal(envelope.Records, &state.Records); err != nil {
			return State{}, fmt.Errorf("decode state %s: %w", filename, err)
		}
	}
	for _, record := range state.Records {
		switch record.Status {
		case "unknown", "success", "pending", "failed", "uncertain":
		default:
			return State{}, fmt.Errorf("invalid deployment record status")
		}
	}
	return state, nil
}

type Error struct {
	Message string
	Cause   error
}

func (err *Error) Error() string { return err.Message }
func (err *Error) Unwrap() error { return err.Cause }

func Apply(ctx context.Context, adapter *docker.Client, root string, policy config.Certificate, snapshot *certificate.Snapshot, previous State, logger *zap.Logger) error {
	return apply(ctx, adapter, root, policy, snapshot, previous, logger, false)
}

func ApplyForced(ctx context.Context, adapter *docker.Client, root string, policy config.Certificate, snapshot *certificate.Snapshot, previous State, logger *zap.Logger) error {
	return apply(ctx, adapter, root, policy, snapshot, previous, logger, true)
}

func apply(ctx context.Context, adapter *docker.Client, root string, policy config.Certificate, snapshot *certificate.Snapshot, previous State, logger *zap.Logger, force bool) error {
	filename := filepath.Join(root, "state", policy.Name, "deployments.json")
	state := State{Version: 1, Records: []Record{}}
	var failures []error
	for _, target := range policy.Deploy {
		rule, _ := json.Marshal(struct {
			Target   config.Target
			Commands [][]string
			CA       certificate.CAIdentity
		}{target, target.Commands, certificate.SelectedCA(policy)})
		digest := sha256.Sum256(rule)
		fingerprint := hex.EncodeToString(digest[:])
		containers, listError := adapter.List(ctx, target.Labels)
		if listError != nil {
			failures = append(failures, &Error{Message: "discover deployment containers failed", Cause: listError})
		}
		if len(containers) == 0 {
			record := newRecord(previous, target.Name, docker.Container{}, snapshot, fingerprint)
			record.Status = "pending"
			if listError != nil {
				record.Status, record.Error = "failed", "container discovery failed"
				for _, old := range previous.Records {
					if old.Target == target.Name && old.Container != "" && old.RuleFingerprint == fingerprint {
						state.Records = append(state.Records, old)
					}
				}
			}
			state.Records = append(state.Records, record)
			continue
		}
		for _, container := range containers {
			record := newRecord(previous, target.Name, container, snapshot, fingerprint)
			var cached *Record
			if !force && container.InspectError == nil {
				for _, old := range previous.Records {
					if old.Target == record.Target && old.Container == record.Container &&
						old.StartedAt == record.StartedAt && old.Fingerprint == record.Fingerprint &&
						old.RuleFingerprint == record.RuleFingerprint && old.Status == "success" {
						cached = &old
						break
					}
				}
			}
			unchanged, err := applyContainer(ctx, adapter, root, target, container, snapshot, cached != nil)
			if err == nil && unchanged {
				state.Records = append(state.Records, *cached)
				continue
			}
			if err == nil {
				record.Status, record.DeployedAt = "success", time.Now().UTC()
			} else {
				record.Status, record.Error = "failed", err.Error()
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					record.Status = "uncertain"
				}
				failures = append(failures, err)
			}
			state.Records = append(state.Records, record)
			logger.Info("deployment attempted", zap.String("certificate", policy.Name),
				zap.String("target", target.Name), zap.String("container", container.ID),
				zap.String("status", record.Status), zap.String("error", record.Error))
		}
	}
	if err := storage.WriteJSON(filename, state); err != nil {
		failures = append(failures, &Error{Message: "commit deployment state failed", Cause: err})
	}
	return errors.Join(failures...)
}

func newRecord(previous State, target string, container docker.Container, snapshot *certificate.Snapshot, rule string) Record {
	record := Record{
		Target: target, Container: container.ID, StartedAt: container.StartedAt,
		Fingerprint: snapshot.Metadata.Fingerprint, RuleFingerprint: rule,
		Attempts: 1, AttemptedAt: time.Now().UTC(),
	}
	for _, old := range previous.Records {
		if old.Target == target && old.Container == container.ID {
			record.Attempts = old.Attempts + 1
			break
		}
	}
	return record
}

func applyContainer(ctx context.Context, adapter *docker.Client, root string, target config.Target, container docker.Container, snapshot *certificate.Snapshot, verify bool) (unchanged bool, result error) {
	if container.InspectError != nil {
		return false, &Error{Message: "inspect container failed", Cause: container.InspectError}
	}
	digest := sha256.Sum256([]byte(container.ID))
	release, err := storage.Lock(ctx, filepath.Join(root, "locks", "container-"+hex.EncodeToString(digest[:])+".lock"))
	if err != nil {
		return false, &Error{Message: "container lock failed", Cause: err}
	}
	defer func() {
		if err := release(); err != nil {
			result = errors.Join(result, &Error{Message: "release container lock failed", Cause: err})
		}
	}()
	kinds := make([]string, 0, len(target.Files))
	for kind := range target.Files {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	files := make([]docker.File, 0, len(kinds))
	names := map[string]string{"cert": "cert.pem", "chain": "chain.pem", "fullchain": "fullchain.pem", "key": "privkey.pem", "pem": "combined.pem"}
	for _, kind := range kinds {
		file := target.Files[kind]
		data, exists := snapshot.Files[names[kind]]
		if !exists {
			return false, fmt.Errorf("deployment file kind is unavailable")
		}
		files = append(files, docker.File{Path: file.Path, Data: data, Mode: int64(file.Mode), UID: file.UID, GID: file.GID})
	}
	if verify {
		unchanged = true
		for _, file := range files {
			actual, err := adapter.Read(ctx, container.ID, file.Path)
			if err != nil || !bytes.Equal(actual, file.Data) {
				unchanged = false
				break
			}
		}
		if unchanged {
			return true, nil
		}
	}
	if err := adapter.Put(ctx, container.ID, files); err != nil {
		message := "container copy failed; remote files may be partially updated"
		for _, reason := range []string{"read-only", "permission denied", "no such file or directory", "symbolic link", "ancestor is not a directory", "target is not a regular file", "invalid absolute container file path"} {
			if strings.Contains(strings.ToLower(err.Error()), reason) {
				message = "container copy failed: " + reason + "; remote files may be partially updated"
				break
			}
		}
		return false, &Error{Message: message, Cause: err}
	}
	if err := adapter.Exec(ctx, container.ID, target.ExecUser, target.Commands); err != nil {
		return false, &Error{Message: "container command failed; remote process termination is not guaranteed", Cause: err}
	}
	return false, nil
}
