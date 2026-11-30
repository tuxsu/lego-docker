package docker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
	"go.uber.org/zap"
)

type Client struct {
	api         *client.Client
	apiTimeout  time.Duration
	execTimeout time.Duration
	logger      *zap.Logger
}

type Container struct {
	ID           string
	Name         string
	StartedAt    string
	InspectError error
}

type File struct {
	Path string
	Data []byte
	Mode int64
	UID  int
	GID  int
}

func New(host string, apiTimeout, execTimeout time.Duration, logger *zap.Logger) (*Client, error) {
	if apiTimeout <= 0 || execTimeout <= 0 {
		return nil, fmt.Errorf("docker timeouts must be positive")
	}
	if host == "" {
		host = os.Getenv("DOCKER_HOST")
	}
	if host == "" {
		host = client.DefaultDockerHost
	}
	if err := validateHost(host); err != nil {
		return nil, err
	}
	api, err := client.New(client.WithTLSClientConfigFromEnv(), client.WithHost(host))
	if err != nil {
		return nil, fmt.Errorf("create docker client: %w", err)
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	return &Client{api: api, apiTimeout: apiTimeout, execTimeout: execTimeout, logger: logger}, nil
}

func validateHost(host string) error {
	endpoint, err := url.Parse(host)
	if err != nil {
		return fmt.Errorf("invalid docker host: %w", err)
	}
	if endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return fmt.Errorf("docker host must not contain credentials, query, or fragment")
	}
	switch endpoint.Scheme {
	case "unix", "npipe":
		if endpoint.Host == "" && endpoint.Path == "" {
			return fmt.Errorf("docker socket path is empty")
		}
		return nil
	case "tcp":
		if endpoint.Hostname() == "" || endpoint.Path != "" {
			return fmt.Errorf("invalid docker TCP host")
		}
		address := net.ParseIP(endpoint.Hostname())
		loopback := strings.EqualFold(endpoint.Hostname(), "localhost") || address != nil && address.IsLoopback()
		certPath := os.Getenv("DOCKER_CERT_PATH")
		verify := os.Getenv("DOCKER_TLS_VERIFY") != ""
		if certPath != "" && !verify {
			return fmt.Errorf("Docker TLS requires DOCKER_TLS_VERIFY")
		}
		if !loopback && (certPath == "" || !verify) {
			return fmt.Errorf("remote Docker TCP requires verified TLS and DOCKER_CERT_PATH")
		}
		return nil
	default:
		return fmt.Errorf("unsupported Docker host scheme %q", endpoint.Scheme)
	}
}

func (c *Client) Close() error {
	return c.api.Close()
}

func (c *Client) List(ctx context.Context, labels map[string]string) ([]Container, error) {
	listCtx, cancelList := context.WithTimeout(ctx, c.apiTimeout)
	filters := client.Filters{}.Add("status", "running")
	for key, value := range labels {
		filters.Add("label", key+"="+value)
	}
	listed, err := c.api.ContainerList(listCtx, client.ContainerListOptions{Filters: filters})
	cancelList()
	if err != nil {
		return nil, fmt.Errorf("list Docker containers: %w", err)
	}
	result := make([]Container, 0, len(listed.Items))
	var failures []error
	for _, summary := range listed.Items {
		matches := true
		for key, value := range labels {
			actual, exists := summary.Labels[key]
			if !exists || actual != value {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		inspectCtx, cancelInspect := context.WithTimeout(ctx, c.apiTimeout)
		inspected, err := c.api.ContainerInspect(inspectCtx, summary.ID, client.ContainerInspectOptions{})
		cancelInspect()
		if errdefs.IsNotFound(err) {
			continue
		}
		if err == nil && inspected.Container.State != nil && inspected.Container.State.Running &&
			(inspected.Container.ID != summary.ID || inspected.Container.State.StartedAt == "") {
			err = fmt.Errorf("container inspection has invalid identity or start time")
		}
		if err != nil {
			failure := fmt.Errorf("inspect container %s: %w", summary.ID, err)
			failures = append(failures, failure)
			result = append(result, Container{ID: summary.ID, InspectError: failure})
			continue
		}
		if inspected.Container.State == nil || !inspected.Container.State.Running {
			continue
		}
		result = append(result, Container{
			ID: summary.ID, Name: strings.TrimPrefix(inspected.Container.Name, "/"),
			StartedAt: inspected.Container.State.StartedAt,
		})
	}
	return result, errors.Join(failures...)
}
