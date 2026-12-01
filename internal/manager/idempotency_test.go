package manager_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/manager"
	"github.com/tuxsu/lego-docker/internal/storage"
)

func TestDeploySkipsSuccessfulUnchangedMaterialAndForceRepeats(test *testing.T) {
	configuration, fixture := deploymentFixture(test)
	configuration.Certificates[0].Deploy[0].Commands = [][]string{{"reload"}}
	var commands atomic.Int32
	fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
		switch {
		case strings.HasSuffix(request.URL.Path, "/exec"):
			commands.Add(1)
			_, _ = fmt.Fprint(writer, `{"Id":"reload"}`)
			return true
		case strings.HasSuffix(request.URL.Path, "/start"):
			execOutput(test, writer, request)
			return true
		case strings.Contains(request.URL.Path, "/exec/"):
			_, _ = io.WriteString(writer, `{"Running":false,"ExitCode":0}`)
			return true
		}
		return false
	}
	service := manager.New(configuration, nil)
	if err := service.Deploy(context.Background(), "", false); err != nil {
		test.Fatal(err)
	}
	before := deploymentState(test, configuration)
	if err := service.Deploy(context.Background(), "", false); err != nil {
		test.Fatal(err)
	}
	after := deploymentState(test, configuration)
	if !reflect.DeepEqual(before, after) {
		beforeJSON, _ := json.Marshal(before)
		afterJSON, _ := json.Marshal(after)
		test.Errorf("unchanged success record changed: %s -> %s", beforeJSON, afterJSON)
	}
	fixture.mutex.Lock()
	copies := len(fixture.copies["first"]) + len(fixture.copies["second"])
	fixture.mutex.Unlock()
	if copies != 6 || commands.Load() != 2 {
		test.Fatalf("unchanged deployment repeated: files=%d reloads=%d", copies, commands.Load())
	}
	if err := service.Deploy(context.Background(), "", true); err != nil {
		test.Fatal(err)
	}
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	if len(fixture.copies["first"]) != 6 || len(fixture.copies["second"]) != 6 || commands.Load() != 4 {
		test.Fatal("force did not repeat all files and reloads")
	}
}

func TestDeployReconcilesEachChangedInputIndependently(test *testing.T) {
	for _, change := range []string{
		"material", "key-encoding", "path", "mode", "uid", "gid", "labels", "exec-user", "commands",
		"target", "restart", "rebuild", "failed", "uncertain", "pending", "missing-record", "inspect-failure",
	} {
		test.Run(change, func(test *testing.T) {
			configuration, fixture := deploymentFixture(test)
			service := manager.New(configuration, nil)
			if err := service.Deploy(context.Background(), "", false); err != nil {
				test.Fatal(err)
			}
			target := &configuration.Certificates[0].Deploy[0]
			expectedFiles := 10
			expectError := false
			switch change {
			case "material", "key-encoding":
				policy := configuration.Certificates[0]
				directory := filepath.Join(lego.NativePath(configuration.Storage.Path, policy), "certificates")
				if change == "material" {
					cert, issuer, key, err := material(policy.Domains)
					if err != nil {
						test.Fatal(err)
					}
					for suffix, data := range map[string][]byte{".crt": append(cert, issuer...), ".issuer.crt": issuer, ".key": key} {
						if err := os.WriteFile(filepath.Join(directory, certificate.NativeName(policy.Name, policy.KeyType)+suffix), data, 0600); err != nil {
							test.Fatal(err)
						}
					}
				} else {
					filename := filepath.Join(directory, certificate.NativeName(policy.Name, policy.KeyType)+".key")
					data, err := os.ReadFile(filename)
					if err != nil {
						test.Fatal(err)
					}
					block, _ := pem.Decode(data)
					key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
					if err != nil {
						test.Fatal(err)
					}
					encoded, err := x509.MarshalECPrivateKey(key.(*ecdsa.PrivateKey))
					if err != nil {
						test.Fatal(err)
					}
					if err := os.WriteFile(filename, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: encoded}), 0600); err != nil {
						test.Fatal(err)
					}
				}
				expectedFiles = 12
			case "path", "mode", "uid", "gid":
				file := target.Files["key"]
				switch change {
				case "path":
					file.Path = "/new/key.pem"
				case "mode":
					file.Mode = 0640
				case "uid":
					file.UID++
				case "gid":
					file.GID++
				}
				target.Files["key"] = file
			case "labels":
				target.Labels["app"] = "changed"
				fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
					if request.URL.Path == "/v1.52/containers/json" {
						app := "web"
						if strings.Contains(request.URL.Query().Get("filters"), "changed") {
							app = "changed"
						}
						_, _ = fmt.Fprintf(writer, `[{"Id":"first","Labels":{"app":%q,"managed":""}},{"Id":"second","Labels":{"app":%q,"managed":""}}]`, app, app)
						return true
					}
					return false
				}
			case "exec-user":
				target.ExecUser = "99:100"
			case "commands":
				target.Commands = [][]string{{"reload"}}
				fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
					if strings.HasSuffix(request.URL.Path, "/exec") {
						_, _ = io.WriteString(writer, `{"Id":"reload"}`)
					} else if strings.HasSuffix(request.URL.Path, "/start") {
						execOutput(test, writer, request)
					} else if strings.Contains(request.URL.Path, "/exec/") {
						_, _ = io.WriteString(writer, `{"Running":false,"ExitCode":0}`)
					} else {
						return false
					}
					return true
				}
			case "target":
				target.Name = "renamed"
			case "restart":
				expectedFiles = 9
				fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
					if request.URL.Path == "/v1.52/containers/first/json" {
						_, _ = io.WriteString(writer, `{"Id":"first","State":{"Running":true,"StartedAt":"2026-11-30T02:00:00Z"}}`)
						return true
					}
					return false
				}
			case "rebuild":
				expectedFiles = 9
				fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
					if request.URL.Path == "/v1.52/containers/json" {
						_, _ = io.WriteString(writer, `[{"Id":"replacement","Labels":{"app":"web","managed":""}},{"Id":"second","Labels":{"app":"web","managed":""}}]`)
						return true
					}
					return false
				}
			case "inspect-failure":
				expectedFiles, expectError = 6, true
				fixture.handle = func(writer http.ResponseWriter, request *http.Request) bool {
					if request.URL.Path == "/v1.52/containers/first/json" {
						http.Error(writer, "unavailable", http.StatusInternalServerError)
						return true
					}
					return false
				}
			default:
				expectedFiles = 8
				state := deploymentState(test, configuration)
				if change == "missing-record" {
					state.Records = state.Records[1:]
				} else {
					state.Records[0].Status = change
				}
				if err := storage.WriteJSON(filepath.Join(configuration.Storage.Path, "state", "example", "deployments.json"), state); err != nil {
					test.Fatal(err)
				}
			}
			service = manager.New(configuration, nil)
			err := service.Deploy(context.Background(), "", false)
			if (err != nil) != expectError {
				test.Fatalf("wrong reconcile result: %v", err)
			}
			fixture.mutex.Lock()
			total := 0
			for _, files := range fixture.copies {
				total += len(files)
			}
			fixture.mutex.Unlock()
			if total != expectedFiles {
				test.Fatalf("change not isolated: copied %d files, expected %d", total, expectedFiles)
			}
			state := deploymentState(test, configuration)
			if len(state.Records) != 4 {
				test.Fatal("current records not retained independently")
			}
			if !expectError {
				snapshot, err := service.Snapshot(context.Background(), "example")
				if err != nil {
					test.Fatal(err)
				}
				for _, record := range state.Records {
					if record.Status != "success" || record.Fingerprint != snapshot.Metadata.Fingerprint ||
						change == "rebuild" && record.Container == "first" {
						test.Fatalf("incorrect final record: %+v", record)
					}
				}
				fixture.mutex.Lock()
				for container, headers := range fixture.copies {
					current := map[string]string{}
					for index, header := range headers {
						current[filepath.Base(header.Name)] = fixture.bodies[container][index]
					}
					for name, body := range current {
						output := map[string]string{"cert.pem": "fullchain.pem", "key.pem": "privkey.pem", "combined.pem": "combined.pem"}[name]
						if body != string(snapshot.Files[output]) {
							test.Errorf("container %s has stale %s bytes", container, name)
						}
					}
				}
				fixture.mutex.Unlock()
			}
		})
	}
}
