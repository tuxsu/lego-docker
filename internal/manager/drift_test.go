package manager_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tuxsu/lego-docker/internal/manager"
)

func TestDeployRetainsRelatedRecordsDuringDiscoveryFailureThenPrunesOldContainers(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	service := manager.New(configuration, nil)
	if err := service.Deploy(context.Background(), "", false); err != nil {
		test.Fatal(err)
	}
	before := deploymentState(test, configuration)
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.URL.Path == "/v1.52/containers/json" {
			http.Error(writer, "unavailable", http.StatusServiceUnavailable)
			return true
		}
		return false
	}
	for range 3 {
		if err := service.Deploy(context.Background(), "", false); err == nil {
			test.Fatal("discovery failure reported success")
		}
		state := deploymentState(test, configuration)
		if len(state.Records) != len(before.Records)+2 {
			test.Fatalf("lost related records or accumulated history: %+v", state)
		}
		for _, old := range before.Records {
			found := false
			for _, current := range state.Records {
				found = found || current == old
			}
			if !found {
				test.Fatal("discovery failure removed an associated deployment record")
			}
		}
	}
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.URL.Path == "/v1.52/containers/json" {
			_, _ = writer.Write([]byte(`[{"Id":"replacement","Labels":{"app":"web","managed":""}}]`))
			return true
		}
		return false
	}
	if err := service.Deploy(context.Background(), "", false); err != nil {
		test.Fatal(err)
	}
	state := deploymentState(test, configuration)
	if len(state.Records) != 2 {
		test.Fatalf("obsolete records retained: %+v", state)
	}
	for _, record := range state.Records {
		if record.Container != "replacement" || record.Status != "success" {
			test.Fatalf("invalid current record: %+v", record)
		}
	}
}

func TestDeployRepairsRemoteDriftWithoutLego(test *testing.T) {
	for _, change := range []string{"missing", "corrupt"} {
		test.Run(change, func(test *testing.T) {
			configuration, fixture := deploymentFixture(test)
			configuration.Certificates[0].Deploy[0].Commands = [][]string{{"reload"}}
			var reloads atomic.Int32
			fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
				switch {
				case strings.HasSuffix(request.URL.Path, "/exec"):
					reloads.Add(1)
					_, _ = fmt.Fprint(writer, `{"Id":"reload"}`)
				case strings.HasSuffix(request.URL.Path, "/start"):
					execOutput(test, writer, request)
				case strings.Contains(request.URL.Path, "/exec/"):
					_, _ = io.WriteString(writer, `{"Running":false,"ExitCode":0}`)
				default:
					return false
				}
				return true
			}
			trace := configuration.Certificates[0].Env["FIXTURE_TRACE"]
			before, err := os.ReadFile(trace)
			if err != nil {
				test.Fatal(err)
			}
			service := manager.New(configuration, nil)
			if err := service.Deploy(context.Background(), "", false); err != nil {
				test.Fatal(err)
			}
			fixture.mutex.Lock()
			expected := fixture.remote["first"]["/tls/key.pem"].data
			if change == "missing" {
				delete(fixture.remote["first"], "/tls/key.pem")
			} else {
				file := fixture.remote["first"]["/tls/key.pem"]
				file.data = []byte("corrupted")
				file.header.Size = int64(len(file.data))
				fixture.remote["first"]["/tls/key.pem"] = file
			}
			fixture.mutex.Unlock()
			if err := service.Deploy(context.Background(), "", false); err != nil {
				test.Fatal(err)
			}
			fixture.mutex.Lock()
			first, second := len(fixture.copies["first"]), len(fixture.copies["second"])
			key := fixture.remote["first"]["/tls/key.pem"]
			fixture.mutex.Unlock()
			if first != 5 || second != 3 || reloads.Load() != 3 || !bytes.Equal(key.data, expected) || key.header.Mode != 0600 || key.header.Uid != 21 || key.header.Gid != 22 {
				test.Fatalf("drift repair or unchanged skip failed: first=%d second=%d key=%+v", first, second, key.header)
			}
			after, err := os.ReadFile(trace)
			if err != nil || string(after) != string(before) {
				test.Fatalf("deployment ran Lego: %q -> %q, %v", before, after, err)
			}
		})
	}
}
