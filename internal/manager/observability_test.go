package manager_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/logging"
)

func loggingFixture() int {
	var writers sync.WaitGroup
	for _, output := range []*os.File{os.Stdout, os.Stderr} {
		writers.Go(func() {
			fmt.Fprint(output, "ordinary start\n-----BE")
			fmt.Fprint(output, "GIN PRIVATE KEY-----\nprivate-body\n")
			fmt.Fprint(output, "-----END PRIVATE KEY-----\n")
			fmt.Fprintln(output, strings.Repeat("x", 4080)+os.Getenv("EXTRA_TOKEN")+strings.Repeat("z", 1<<20))
			fmt.Fprint(output, "ordinary tail")
		})
	}
	writers.Wait()
	return 37
}

func TestLegoProcessLoggingProtectsBothStreamsAndPreservesExit(test *testing.T) {
	filename, directory, _ := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	configuration.Certificates[0].Env["FIXTURE_MODE"] = "logging"
	configuration.Certificates[0].Env["EXTRA_TOKEN"] = strings.Repeat("long-secret-", 700)
	data, _ := yaml.Marshal(configuration)
	if err := os.WriteFile(filename, data, 0600); err != nil {
		test.Fatal(err)
	}
	configuration, err = config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	for _, enabled := range []bool{true, false} {
		test.Run(fmt.Sprint(enabled), func(test *testing.T) {
			var output bytes.Buffer
			configuration.Logging.CommandOutput = enabled
			configuration.Logging.Format = "json"
			logger, _, err := logging.New(configuration.Logging, &output, io.Discard, configuration.Secrets())
			if err != nil {
				test.Fatal(err)
			}
			err = lego.Run(context.Background(), configuration.Lego.Binary, directory, configuration.Certificates[0], logger)
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 37 {
				test.Fatalf("lost exit cause: %v", err)
			}
			for _, secret := range []string{"private-body", "long-secret-", "fixture-secret"} {
				if strings.Contains(output.String(), secret) {
					test.Fatalf("process output leaked %q", secret)
				}
			}
			if !strings.Contains(output.String(), `"exit_code":37`) || output.Len() > 15000 {
				test.Fatalf("missing exit context or unbounded output: %s", output.String())
			}
			if enabled && (strings.Count(output.String(), "ordinary tail") != 2 || strings.Contains(output.String(), `"level":"error"`)) {
				test.Fatalf("process streams lost tails or stderr became an error: %s", output.String())
			}
			if !enabled && strings.Contains(output.String(), `"stream":`) {
				test.Fatal("command_output=false leaked raw output")
			}
		})
	}
}
