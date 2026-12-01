package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func TestOfflineFixtureManagerAccountReuse(t *testing.T) {
	directory := t.TempDir()
	binary := filepath.Join(directory, "fixture-lego")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build independent image fixture: %v\n%s", err, output)
	}
	filename := filepath.Join(directory, "config.yaml")
	source := fmt.Sprintf(`version: 1
storage: {path: %q}
lego: {binary: %q}
docker: {enabled: false}
defaults:
  cas: [{name: offline, server: "https://offline.invalid/directory", email: image@example.invalid}]
  dns: cloudflare
certificates:
  - name: example
    domains: [example.invalid]
`, filepath.ToSlash(filepath.Join(directory, "data")), filepath.ToSlash(binary))
	if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	service := manager.New(configuration, nil)
	if err := service.Issue(context.Background(), ""); err != nil {
		t.Fatalf("initial independent fixture issue: %v", err)
	}
	policy := configuration.Certificates[0]
	server, err := url.Parse(policy.AccountIdentity().Server())
	if err != nil {
		t.Fatal(err)
	}
	accountID := lego.AccountID(certificate.SelectedCA(policy))
	account := filepath.Join(lego.NativePath(configuration.Storage.Path, policy), "accounts",
		strings.NewReplacer(":", "_", "/", "_", "\\", "_").Replace(server.Host), accountID)
	before := make(map[string][]byte)
	for _, name := range []string{"account.json", accountID + ".key"} {
		before[name], err = os.ReadFile(filepath.Join(account, name))
		if err != nil {
			t.Fatal(err)
		}
	}
	var record struct {
		ID           string `json:"id"`
		Email        string `json:"email"`
		Server       string `json:"server"`
		Registration struct {
			AccountURL string `json:"accountURL"`
		} `json:"registration"`
	}
	if err := json.Unmarshal(before["account.json"], &record); err != nil ||
		record.ID != accountID || record.Email != policy.AccountIdentity().Email() ||
		record.Server != server.String() || record.Registration.AccountURL == "" {
		t.Fatalf("fixture did not emit native v5 account metadata: %s (%v)", before["account.json"], err)
	}
	for check := 0; check < 2; check++ {
		if err := service.Once(context.Background(), ""); err != nil {
			t.Fatalf("reuse independent fixture through Manager account preflight: %v", err)
		}
	}
	for name, expected := range before {
		actual, err := os.ReadFile(filepath.Join(account, name))
		if err != nil || !bytes.Equal(actual, expected) {
			t.Fatalf("replaced original account %s: %v", name, err)
		}
	}
	calls, err := os.ReadFile(filepath.Join(configuration.Storage.Path, "lego-calls"))
	if err != nil || strings.Count(string(calls), "offline\n") != 3 {
		t.Fatalf("expected issue and two native reuse checks, got %q (%v)", calls, err)
	}
}
