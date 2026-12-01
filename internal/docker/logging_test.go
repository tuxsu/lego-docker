package docker

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/logging"
)

func TestExecPublicStreamsProtectSecretsBeforeBudgetAndInspectExit(t *testing.T) {
	secret := strings.Repeat("secret-value-", 7000)
	for _, enabled := range []bool{true, false} {
		t.Run(map[bool]string{true: "logged", false: "disabled"}[enabled], func(t *testing.T) {
			var output bytes.Buffer
			logger, _, err := logging.New(config.Logging{
				Level: "info", Format: "json", Color: "never", TimeFormat: "RFC3339",
				LevelCase: "lower", Stacktrace: "none", CommandOutput: enabled, MaxLineBytes: 4096,
			}, &output, io.Discard, []string{secret})
			if err != nil {
				t.Fatal(err)
			}
			var inspected atomic.Bool
			adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
				switch {
				case strings.HasSuffix(request.URL.Path, "/exec"):
					_, _ = writer.Write([]byte(`{"Id":"exec"}`))
				case strings.HasSuffix(request.URL.Path, "/start"):
					data := append(streamFrame(1, []byte(secret[:64000])), streamFrame(2, []byte("stderr is information\n-----BEGIN PRIVATE KEY-----\nprivate-body\n"))...)
					data = append(data, streamFrame(1, []byte(secret[64000:]+"\nordinary tail"))...)
					data = append(data, streamFrame(2, []byte("-----END PRIVATE KEY-----\nstderr tail"))...)
					hijackExec(t, writer, request, data)
				case strings.HasSuffix(request.URL.Path, "/json"):
					inspected.Store(true)
					_, _ = writer.Write([]byte(`{"Running":false,"ExitCode":7}`))
				default:
					t.Errorf("unexpected route %s", request.URL.Path)
				}
			})
			adapter.logger = logger
			err = adapter.Exec(context.Background(), "target", "", [][]string{{"command", "private-argv"}})
			if err == nil || !strings.Contains(err.Error(), "status 7") || !inspected.Load() {
				t.Fatalf("lost real exit status: %v", err)
			}
			for _, hidden := range []string{"secret-value-", "private-body", "private-argv"} {
				if strings.Contains(output.String(), hidden) {
					t.Fatalf("unsafe exec output %q", hidden)
				}
			}
			if enabled && (!strings.Contains(output.String(), "ordinary tail") || !strings.Contains(output.String(), "stderr tail") ||
				!strings.Contains(output.String(), `"stream":"stderr"`) || strings.Contains(output.String(), `"level":"error"`)) {
				t.Fatalf("lost normal stream context: %s", output.String())
			}
			if !enabled && strings.Contains(output.String(), `"stream"`) {
				t.Fatal("disabled raw output was logged")
			}
		})
	}
}
