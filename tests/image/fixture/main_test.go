package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"lego-manager/internal/certificate"
	"lego-manager/internal/config"
)

func TestOfflineFixtureProducesValidReusableMaterials(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("MANAGER_DATA_DIR", directory)
	native := filepath.Join(directory, "native")
	arguments := []string{"run", "--path", native, "--cert.name", "example", "--domains", "example.invalid"}
	if err := issueOffline(arguments); err != nil {
		t.Fatal(err)
	}
	materials := make(map[string][]byte)
	for _, suffix := range []string{".crt", ".issuer.crt", ".key"} {
		data, err := os.ReadFile(filepath.Join(native, "certificates", "example"+suffix))
		if err != nil {
			t.Fatal(err)
		}
		materials[suffix] = data
	}
	policy := config.Certificate{Name: "example", Domains: []string{"example.invalid"}, KeyType: "ec256"}
	if _, err := certificate.Parse(policy, materials[".crt"], materials[".issuer.crt"], materials[".key"], time.Now()); err != nil {
		t.Fatal(err)
	}
	account := filepath.Join(native, "accounts", "offline.json")
	if err := os.WriteFile(account, []byte("existing account"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := issueOffline(arguments); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(account)
	if err != nil || string(data) != "existing account" {
		t.Fatalf("account changed: %q, %v", data, err)
	}
}
