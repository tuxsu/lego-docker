package cli_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tuxsu/lego-docker/internal/cli"
)

type credentialFailure struct{}

func (credentialFailure) Write([]byte) (int, error) {
	return 0, errors.New("transport password=do-not-print-this")
}

func TestExecuteNeverPrintsUntrustedArgumentsOrWriterErrors(t *testing.T) {
	var output, diagnostics bytes.Buffer
	if code := cli.Execute(context.Background(), []string{"do-not-print-this"}, &output, &diagnostics); code != 1 {
		t.Fatalf("unexpected exit %d", code)
	}
	if diagnostics.Len() == 0 || strings.Contains(diagnostics.String(), "do-not-print-this") {
		t.Fatal("untrusted command argument escaped")
	}
	diagnostics.Reset()
	if code := cli.Execute(context.Background(), []string{"version"}, credentialFailure{}, &diagnostics); code != 1 {
		t.Fatalf("unexpected exit %d", code)
	}
	if diagnostics.Len() == 0 || strings.Contains(diagnostics.String(), "do-not-print-this") {
		t.Fatal("untrusted output error escaped")
	}
}
