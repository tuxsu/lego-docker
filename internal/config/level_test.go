package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tuxsu/lego-docker/internal/config"
)

func TestReloadReadsOnlyLevelWithStartupPrecedence(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("LOG_LEVEL", "")
	write := func(source string) {
		t.Helper()
		if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("logging: {level: debug, format: invalid}\ncertificates: '${UNSET_RELOAD_SECRET}'\n")
	if level, err := config.LoadLogLevel(filename, ""); err != nil || level != "debug" {
		t.Fatalf("level-only reload rejected unrelated configuration: %q %v", level, err)
	}
	t.Setenv("LOG_LEVEL", "warn")
	if level, err := config.LoadLogLevel(filename, ""); err != nil || level != "warn" {
		t.Fatalf("environment lost precedence: %q %v", level, err)
	}
	if level, err := config.LoadLogLevel(filename, "error"); err != nil || level != "error" {
		t.Fatalf("CLI lost precedence: %q %v", level, err)
	}
	t.Setenv("LOG_LEVEL", "")
	write("logging: {level: invalid-sensitive-value}\n")
	if _, err := config.LoadLogLevel(filename, ""); err == nil || err.Error() != "logging.level is invalid" {
		t.Fatalf("invalid level accepted or disclosed: %v", err)
	}
	write("logging: {level: '${RELOADED_LEVEL}'}\n")
	t.Setenv("RELOADED_LEVEL", "info")
	if level, err := config.LoadLogLevel(filename, ""); err != nil || level != "info" {
		t.Fatalf("level environment expansion failed: %q %v", level, err)
	}
	for _, source := range []string{"not-a-mapping\n", "logging: not-a-mapping\n", "logging: {level: info, level: debug}\n"} {
		write(source)
		if _, err := config.LoadLogLevel(filename, ""); err == nil {
			t.Fatalf("invalid logging structure accepted: %s", source)
		}
	}
}
