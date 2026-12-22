package logging_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/logging"
)

func TestEABKeysAreRedactedWithoutConfiguredSecretValues(t *testing.T) {
	var output bytes.Buffer
	logger, _, err := logging.New(options(), &output, io.Discard, nil)
	if err != nil {
		t.Fatal(err)
	}
	logger.With(zap.String("eab.kid", "unknown-kid-value"), zap.String("hmac_file", "unknown-source-path")).
		Info("credential diagnostics", zap.Any("context", map[string]any{"EAB": map[string]any{"hmac": "unknown-hmac-value"}}),
			zap.String("skid", "ordinary-value"))
	text := output.String()
	for _, secret := range []string{"unknown-kid-value", "unknown-source-path", "unknown-hmac-value"} {
		if strings.Contains(text, secret) {
			t.Fatal("EAB field escaped key-based protection")
		}
	}
	if !strings.Contains(text, "ordinary-value") || !strings.Contains(text, "[REDACTED]") {
		t.Fatal("EAB field protection removed unrelated output")
	}
}

func TestCorePrivateBlocksRequireMatchingEnd(t *testing.T) {
	block := "before block -----BEGIN RSA PRIVATE KEY-----\nprivate-body-one\n" +
		"-----END EC PRIVATE KEY-----\nprivate-body-two\n-----END RSA PRIVATE KEY----- after block"
	var output bytes.Buffer
	logger, _, err := logging.New(options(), &output, io.Discard, nil)
	if err != nil {
		t.Fatal(err)
	}
	logger.Named(block).With(zap.String("context", block)).Info(block, zap.Error(errors.New(block)))
	if strings.Contains(output.String(), "private-body") ||
		!strings.Contains(output.String(), "before block") || !strings.Contains(output.String(), "after block") {
		t.Fatalf("Core private block leaked or ordinary context was lost: %s", output.String())
	}
}

func TestStreamRedactsJSONEncodedCredentialPaths(t *testing.T) {
	var output bytes.Buffer
	logger, _, err := logging.New(options(), &output, io.Discard, []string{`C:\private\kid.txt`})
	if err != nil {
		t.Fatal(err)
	}
	writer := logging.NewLineWriter(logger, "stdout")
	_, err = io.WriteString(writer, `{"error":"cannot read C:\\private\\kid.txt"}`)
	if err := errors.Join(err, writer.Close()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "kid.txt") || !strings.Contains(output.String(), "[REDACTED]") {
		t.Fatal("JSON-escaped credential path escaped stream redaction")
	}
}

func TestStreamPrivateBlocksAcrossWrites(t *testing.T) {
	for _, ending := range []string{"-----END PRIVATE KEY-----\nafter block\n", ""} {
		t.Run(ending, func(t *testing.T) {
			var output bytes.Buffer
			logger, _, err := logging.New(options(), &output, io.Discard, nil)
			if err != nil {
				t.Fatal(err)
			}
			writer := logging.NewLineWriter(logger, "stdout")
			for _, piece := range []string{"ordinary\n-----BE", "GIN PRIVATE KEY-----\n", "private-body-one\nprivate-",
				"body-two\n-----END PUBLIC KEY-----\nprivate-body-three\n", ending} {
				if count, err := io.WriteString(writer, piece); count != len(piece) || err != nil {
					t.Fatalf("did not drain: %d %v", count, err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			text := output.String()
			if strings.Contains(text, "private-body") || !strings.Contains(text, "ordinary") || !strings.Contains(text, "[REDACTED]") {
				t.Fatalf("private block escaped or ordinary output lost: %s", text)
			}
			if ending != "" && !strings.Contains(text, "after block") {
				t.Fatal("normal output after private block was lost")
			}
		})
	}
}

func TestStreamTotalBudgetCapsEvenOneHugeLineAndStillDrains(t *testing.T) {
	var output bytes.Buffer
	settings := options()
	settings.MaxLineBytes = 1 << 20
	logger, _, err := logging.New(settings, &output, io.Discard, nil)
	if err != nil {
		t.Fatal(err)
	}
	writer := logging.NewLineWriter(logger, "stdout")
	input := strings.Repeat("x", 1<<20)
	if count, err := io.WriteString(writer, input); count != len(input) || err != nil {
		t.Fatalf("did not drain huge line: %d %v", count, err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if output.Len() > (64<<10)+512 || !strings.Contains(output.String(), `"truncated":true`) {
		t.Fatalf("total output budget was exceeded: %d", output.Len())
	}
}

func TestStreamProtectsKnownSecretsBeforeTruncating(t *testing.T) {
	for _, secret := range []string{"credential-prefix-not-for-output", strings.Repeat("s", 8192), "multi\nline\ncredential"} {
		t.Run(string(rune(len(secret))), func(t *testing.T) {
			var output bytes.Buffer
			settings := options()
			settings.MaxLineBytes = 4096
			logger, _, err := logging.New(settings, &output, io.Discard, []string{secret})
			if err != nil {
				t.Fatal(err)
			}
			writer := logging.NewLineWriter(logger, "stderr")
			input := strings.Repeat("x", 4080) + secret + strings.Repeat("z", 1<<20) + "\nafter truncation"
			for start := 0; start < len(input); start += 13 {
				piece := input[start:min(start+13, len(input))]
				if count, err := io.WriteString(writer, piece); count != len(piece) || err != nil {
					t.Fatalf("did not drain: %d %v", count, err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			text := output.String()
			if strings.Contains(text, secret[:min(16, len(secret))]) || !strings.Contains(text, "after truncation") || output.Len() > 6000 {
				t.Fatal("secret prefix escaped truncation or stream was not bounded and drained")
			}
		})
	}
}
