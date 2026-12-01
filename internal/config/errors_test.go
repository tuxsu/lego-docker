package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tuxsu/lego-docker/internal/config"
)

func TestMissingConfigurationHasSafeErrorAndOriginalCause(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "credential-not-for-output")
	_, err := config.Load(filename, config.Overrides{})
	var pathError *os.PathError
	if err == nil || strings.Contains(err.Error(), "credential-not-for-output") ||
		!errors.Is(err, os.ErrNotExist) || !errors.As(err, &pathError) {
		t.Fatalf("expected safe message and original file error, got %v", err)
	}
}

func TestMissingCredentialFileHasSafeErrorAndOriginalCause(t *testing.T) {
	t.Setenv("CONFIG_FILE", "")
	t.Setenv("LOG_LEVEL", "")
	directory := t.TempDir()
	filename := filepath.Join(directory, "config.yaml")
	secretPath := filepath.Join(directory, "credential-not-for-output")
	source := "version: 1\ndefaults: {cas: [{name: primary, email: admin@example.test, server: 'https://ca.example/directory'}], dns: cloudflare}\ncertificates:\n" +
		"  - name: example\n    domains: [example.test]\n    env: {CF_DNS_API_TOKEN_FILE: " + secretPath + "}\n"
	if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := config.Load(filename, config.Overrides{})
	var pathError *os.PathError
	if err == nil || strings.Contains(err.Error(), secretPath) || !errors.Is(err, os.ErrNotExist) ||
		!errors.As(err, &pathError) {
		t.Fatalf("credential failure lost its safe message or cause: %v", err)
	}
}
