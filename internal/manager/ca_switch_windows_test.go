package manager_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func TestCASwitchExportFailureRetainsPreviousSnapshot(test *testing.T) {
	filename, root, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	before := publishedFiles(test, root)
	configuration = changedCA(test, configuration, "name")
	recovery, err := os.Open(filepath.Join(root, "state", "example", "recovery.pem"))
	if err != nil {
		test.Fatal(err)
	}
	defer recovery.Close()
	if err := manager.New(configuration, nil).Once(context.Background(), "example"); err == nil {
		test.Fatal("publication succeeded while Windows denied replacing recovery copy")
	}
	if !reflect.DeepEqual(before, publishedFiles(test, root)) {
		test.Fatal("failed export changed previous fixed outputs or recovery copy")
	}
	if err := recovery.Close(); err != nil {
		test.Fatal(err)
	}
	configuration.Lego.Binary = filepath.Join(test.TempDir(), "must-not-run.exe")
	if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
		test.Fatalf("retry did not recover valid selected native materials: %v", err)
	}
	if calls, _ := os.ReadFile(trace); string(calls) != "xx" {
		test.Fatalf("export retry requested another certificate: %q", calls)
	}
}
