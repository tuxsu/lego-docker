package docker

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"go.uber.org/zap"
)

func cleanEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{"DOCKER_HOST", "DOCKER_CERT_PATH", "DOCKER_TLS_VERIFY", "DOCKER_API_VERSION"} {
		t.Setenv(name, "")
	}
}

func mockClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	cleanEnv(t)
	t.Setenv("DOCKER_API_VERSION", "invalid-version-must-not-disable-negotiation")
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/_ping" {
			writer.Header().Set("API-Version", "1.52")
			return
		}
		if !strings.HasPrefix(request.URL.Path, "/v1.52/") {
			t.Errorf("unnegotiated path %q", request.URL.Path)
			http.Error(writer, "unexpected API version", http.StatusBadRequest)
			return
		}
		handler(writer, request)
	}))
	t.Cleanup(server.Close)
	adapter, err := New(strings.Replace(server.URL, "http://", "tcp://", 1), time.Second, time.Second, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Close() })
	return adapter
}

func statHeader(t *testing.T, writer http.ResponseWriter, stat container.PathStat) {
	t.Helper()
	data, err := json.Marshal(stat)
	if err != nil {
		t.Fatal(err)
	}
	writer.Header().Set("X-Docker-Container-Path-Stat", base64.StdEncoding.EncodeToString(data))
}

func TestNewValidatesConnection(t *testing.T) {
	cleanEnv(t)
	for _, host := range []string{"tcp://remote.example:2375", "tcp://192.0.2.1:2375", "http://localhost", "tcp://user@localhost:2375", "tcp://localhost:2375/path", "tcp://localhost:2375?q=1", "tcp://"} {
		if adapter, err := New(host, time.Second, time.Second, nil); err == nil {
			_ = adapter.Close()
			t.Errorf("accepted unsafe host %q", host)
		}
	}
	for _, host := range []string{"tcp://localhost:2375", "tcp://127.0.0.1:2375", "tcp://[::1]:2375", "unix:///var/run/docker.sock", "npipe:////./pipe/docker_engine"} {
		if strings.HasPrefix(host, "npipe:") && runtime.GOOS != "windows" {
			if adapter, err := New(host, time.Second, time.Second, nil); err == nil {
				_ = adapter.Close()
				t.Errorf("accepted Windows named pipe on %s", runtime.GOOS)
			}
			continue
		}
		adapter, err := New(host, time.Second, time.Second, nil)
		if err != nil {
			t.Errorf("%s: %v", host, err)
			continue
		}
		_ = adapter.Close()
	}
	if _, err := New("", 0, time.Second, nil); err == nil {
		t.Fatal("accepted zero timeout")
	}
	t.Setenv("DOCKER_HOST", "tcp://remote.example:2375")
	if _, err := New("", time.Second, time.Second, nil); err == nil {
		t.Fatal("ignored insecure environment host")
	}
	t.Setenv("DOCKER_CERT_PATH", t.TempDir())
	if _, err := New("tcp://localhost:2376", time.Second, time.Second, nil); err == nil {
		t.Fatal("accepted unverified TLS")
	}
	t.Setenv("DOCKER_TLS_VERIFY", "1")
	if _, err := New("tcp://remote.example:2376", time.Second, time.Second, nil); err == nil {
		t.Fatal("accepted missing TLS credentials")
	}
}

func TestVerifiedTLSFromEnvironment(t *testing.T) {
	cleanEnv(t)
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/_ping" {
			writer.Header().Set("API-Version", "1.52")
			return
		}
		_, _ = writer.Write([]byte("[]"))
	}))
	defer server.Close()
	directory := t.TempDir()
	certificate := server.TLS.Certificates[0]
	if err := os.WriteFile(filepath.Join(directory, "ca.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Certificate[0]}), 0600); err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Certificate[0]})
	privateBytes, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	privateKey := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateBytes})
	for name, data := range map[string][]byte{"cert.pem": certPEM, "key.pem": privateKey} {
		if err := os.WriteFile(filepath.Join(directory, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DOCKER_CERT_PATH", directory)
	t.Setenv("DOCKER_TLS_VERIFY", "1")
	adapter, err := New(strings.Replace(server.URL, "https://", "tcp://", 1), time.Second, time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer adapter.Close()
	if _, err := adapter.List(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestListLabelsAndStartedAt(t *testing.T) {
	inspects := 0
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/v1.52/containers/json" {
			var filters map[string]map[string]bool
			if err := json.Unmarshal([]byte(request.URL.Query().Get("filters")), &filters); err != nil {
				t.Error(err)
			}
			if !filters["status"]["running"] || !filters["label"]["app=web"] || !filters["label"]["managed="] {
				t.Errorf("incorrect filters: %v", filters)
			}
			_, _ = writer.Write([]byte(`[
				{"Id":"running","Labels":{"app":"web","managed":""}},
				{"Id":"wrong","Labels":{"app":"other","managed":""}},
				{"Id":"missing","Labels":{"app":"web"}},
				{"Id":"gone","Labels":{"app":"web","managed":""}},
				{"Id":"stopped","Labels":{"app":"web","managed":""}}
			]`))
			return
		}
		inspects++
		switch request.URL.Path {
		case "/v1.52/containers/running/json":
			_, _ = writer.Write([]byte(`{"Id":"running","Name":"/web","State":{"Running":true,"StartedAt":"2026-11-30T01:02:03Z"}}`))
		case "/v1.52/containers/gone/json":
			writer.WriteHeader(http.StatusNotFound)
		case "/v1.52/containers/stopped/json":
			_, _ = writer.Write([]byte(`{"State":{"Running":false}}`))
		default:
			t.Errorf("unexpected inspection %s", request.URL.Path)
			writer.WriteHeader(http.StatusInternalServerError)
		}
	})
	listed, err := adapter.List(context.Background(), map[string]string{"app": "web", "managed": ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0] != (Container{ID: "running", Name: "web", StartedAt: "2026-11-30T01:02:03Z"}) || inspects != 3 {
		t.Fatalf("result %v, inspections %d", listed, inspects)
	}
}

func TestListDeadline(t *testing.T) {
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		<-request.Context().Done()
	})
	adapter.apiTimeout = 30 * time.Millisecond
	started := time.Now()
	if _, err := adapter.List(context.Background(), nil); err == nil {
		t.Fatal("missing deadline error")
	}
	if time.Since(started) > time.Second {
		t.Fatal("deadline was not bounded")
	}
}

func TestListKeepsHealthyContainersWhenInspectionFailsOrIdentityIsInvalid(t *testing.T) {
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/v1.52/containers/json":
			_, _ = io.WriteString(writer, `[{"Id":"broken"},{"Id":"mismatch"},{"Id":"missing-time"},{"Id":"healthy"}]`)
		case "/v1.52/containers/broken/json":
			http.Error(writer, "inspection unavailable", http.StatusInternalServerError)
		case "/v1.52/containers/mismatch/json":
			_, _ = io.WriteString(writer, `{"Id":"another","State":{"Running":true,"StartedAt":"2026-11-30T01:02:03Z"}}`)
		case "/v1.52/containers/missing-time/json":
			_, _ = io.WriteString(writer, `{"Id":"missing-time","State":{"Running":true}}`)
		case "/v1.52/containers/healthy/json":
			_, _ = io.WriteString(writer, `{"Id":"healthy","State":{"Running":true,"StartedAt":"2026-11-30T01:02:03Z"}}`)
		default:
			t.Errorf("unexpected route %s", request.URL.Path)
		}
	})
	containers, err := adapter.List(context.Background(), nil)
	if err == nil || len(containers) != 4 {
		t.Fatalf("failed inspections lost healthy discovery: %+v %v", containers, err)
	}
	for _, container := range containers[:3] {
		if container.InspectError == nil {
			t.Fatalf("invalid container is eligible for deployment: %+v", container)
		}
	}
	if containers[3].ID != "healthy" || containers[3].InspectError != nil {
		t.Fatalf("healthy container unavailable: %+v", containers[3])
	}
}
