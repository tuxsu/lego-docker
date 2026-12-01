package manager_test

import (
	"context"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func TestManagerTaskLogsCarryCertificateOperationAndUniqueIDs(test *testing.T) {
	filename, _, _ := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	core, observed := observer.New(zap.DebugLevel)
	service := manager.New(configuration, zap.New(core))
	for range 2 {
		if err := service.Issue(context.Background(), "example"); err != nil {
			test.Fatal(err)
		}
	}
	begins, ends := observed.FilterMessage("task started").All(), observed.FilterMessage("task completed").All()
	if len(begins) != 2 || len(ends) != 2 {
		test.Fatalf("missing task lifecycle: %v", observed.All())
	}
	previous := ""
	for index, begin := range begins {
		fields := begin.ContextMap()
		identifier, _ := fields["task_id"].(string)
		final := ends[index].ContextMap()
		if identifier == "" || identifier == previous || fields["certificate"] != "example" || fields["operation"] != "issue" ||
			final["task_id"] != identifier || final["success"] != true || final["duration"] == nil {
			test.Fatalf("missing task context: %v / %v", fields, final)
		}
		previous = identifier
	}
	for _, entry := range observed.FilterMessage("Lego process completed").All() {
		if entry.ContextMap()["task_id"] != begins[0].ContextMap()["task_id"] {
			test.Fatalf("process lost task context: %v", entry)
		}
	}
}
