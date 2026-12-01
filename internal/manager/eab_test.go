package manager_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/cli"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/logging"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func eabFixture(options map[string][]string) int {
	if os.Getenv("FIXTURE_EAB") != "true" {
		return 0
	}
	kid, hmac := "private-eab-kid", "c2VjcmV0LWVhYg=="
	if expected := os.Getenv("FIXTURE_EXPECT_EAB_KID"); expected != "" {
		kid = expected
	}
	if expected := os.Getenv("FIXTURE_EXPECT_EAB_HMAC"); expected != "" {
		hmac = expected
	}
	hmacPath := filepath.ToSlash(filepath.Join(filepath.Dir(os.Getenv("FIXTURE_TRACE")), "private-eab-hmac"))
	if strings.Join(options["--eab"], "") != "true" || strings.Join(options["--eab.kid"], "") != kid ||
		strings.Join(options["--eab.hmac"], "") != hmac ||
		os.Getenv("LEGO_EAB") != "" || os.Getenv("LEGO_EAB_KID") != "" || os.Getenv("LEGO_EAB_HMAC") != "" {
		fmt.Fprintln(os.Stderr, "EAB fixture rejected credentials")
		return 44
	}
	for _, stream := range []*os.File{os.Stdout, os.Stderr} {
		fmt.Fprint(stream, strings.Repeat("x", 4080))
		for _, value := range []string{kid, hmac, hmacPath} {
			for index := 0; index < len(value); index += 3 {
				fmt.Fprint(stream, value[index:min(index+3, len(value))])
			}
			fmt.Fprintln(stream)
		}
		fmt.Fprintln(stream, strings.Repeat("z", 100000))
	}
	if os.Getenv("FIXTURE_EAB_FAIL") == "true" {
		return 45
	}
	return 0
}

func eabConfiguration(t *testing.T) (string, string, string, string) {
	t.Helper()
	filename, dataDirectory, trace := fixtureConfig(t)
	hmacPath := filepath.Join(filepath.Dir(filename), "private-eab-hmac")
	if err := os.WriteFile(hmacPath, []byte("c2VjcmV0LWVhYg==\n"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Replace(string(data), "server: 'https://acme-v02.api.letsencrypt.org/directory'}",
		"server: 'https://acme-v02.api.letsencrypt.org/directory', eab: {enabled: true, kid: private-eab-kid, hmac_file: '"+filepath.ToSlash(hmacPath)+"'}}", 1)
	source += "      FIXTURE_EAB: 'true'\n      LEGO_EAB: hostile-configured-eab\n      LEGO_EAB_KID: hostile-configured-kid\n      LEGO_EAB_HMAC: hostile-configured-hmac\n"
	if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return filename, dataDirectory, trace, hmacPath
}

func TestEABIssueNoDeployUsesOfficialFlagsAndProtectsAllOutput(t *testing.T) {
	filename, dataDirectory, trace, hmacPath := eabConfiguration(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		writer.WriteHeader(500)
	}))
	defer server.Close()
	data, _ := os.ReadFile(filename)
	source := strings.Replace(string(data), "docker: {enabled: false}", "docker: {enabled: true, host: '"+strings.Replace(server.URL, "http://", "tcp://", 1)+"'}", 1)
	if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"LEGO_EAB", "LEGO_EAB_KID", "LEGO_EAB_HMAC", "LEGO_SERVER", "LEGO_EMAIL", "LEGO_RENEW_FORCE"} {
		t.Setenv(name, "hostile-inherited")
	}
	var stdout, stderr bytes.Buffer
	if code := cli.Execute(context.Background(), []string{"issue", "--config", filename, "--no-deploy"}, &stdout, &stderr); code != 0 {
		t.Fatalf("EAB no-deploy failed: exit=%d diagnostics=%s", code, stderr.String())
	}
	if requests.Load() != 0 {
		t.Fatal("no-deploy initialized Docker")
	}
	calls, err := os.ReadFile(trace)
	if err != nil || string(calls) != "x" {
		t.Fatal("fixture issuance did not run exactly once")
	}
	assertEABOutput(t, stdout.String()+stderr.String(), hmacPath)
	if err := filepath.WalkDir(dataDirectory, func(path string, entry os.DirEntry, walkError error) error {
		if walkError != nil || entry.IsDir() {
			return walkError
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, secret := range []string{"private-eab-kid", "c2VjcmV0LWVhYg==", filepath.ToSlash(hmacPath), hmacPath, "fixture-secret"} {
			if strings.Contains(string(data), secret) {
				t.Fatal("credential escaped into managed persistent data")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func assertEABOutput(t *testing.T, output, hmacPath string) {
	t.Helper()
	for _, secret := range []string{"private-eab-kid", "c2VjcmV0LWVhYg==", filepath.ToSlash(hmacPath), hmacPath, "fixture-secret"} {
		if strings.Contains(output, secret) {
			t.Fatal("EAB or DNS secret escaped diagnostics")
		}
	}
	if !strings.Contains(output, "[REDACTED]") || len(output) > 150000 {
		t.Fatal("output was not redacted and bounded")
	}
}

func TestEABRotationReusesCertificateAndErrorsRetainCause(t *testing.T) {
	filename, _, trace, hmacPath := eabConfiguration(t)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	logger, _, err := logging.New(configuration.Logging, &stdout, &stderr, configuration.Secrets())
	if err != nil {
		t.Fatal(err)
	}
	logger = logger.With(zap.String("kid", "private-eab-kid"), zap.String("hmac_file", hmacPath))
	logger.Info("EAB diagnostics", zap.Error(errors.New("private-eab-kid c2VjcmV0LWVhYg==")))
	if err := manager.New(configuration, logger).Issue(context.Background(), "example"); err != nil {
		t.Fatal(err)
	}
	identity := configuration.Certificates[0].AccountIdentity()
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(filepath.Dir(filename), "rotated-eab-hmac")
	for _, path := range []string{hmacPath, replacement} {
		if err := os.WriteFile(path, []byte("bmV3LXNlY3JldA\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for name, source := range map[string]string{
		"kid and file contents": strings.ReplaceAll(string(data), "private-eab-kid", "rotated-eab-kid"),
		"file path":             strings.ReplaceAll(string(data), filepath.ToSlash(hmacPath), filepath.ToSlash(replacement)),
		"file to inline":        strings.ReplaceAll(string(data), "hmac_file: '"+filepath.ToSlash(hmacPath)+"'", "hmac: bmV3LXNlY3JldA"),
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			rotated, err := config.Load(filename, config.Overrides{})
			if err != nil {
				t.Fatal(err)
			}
			if rotated.Certificates[0].AccountIdentity() != identity || rotated.Certificates[0].EAB().HMAC != "bmV3LXNlY3JldA" {
				t.Fatal("rotation changed identity or did not read new credentials")
			}
			if err := manager.New(rotated, logger).Issue(context.Background(), "example"); err != nil {
				t.Fatal(err)
			}
		})
	}
	calls, _ := os.ReadFile(trace)
	if string(calls) != "x" {
		t.Fatal("EAB rotation forced issuance of existing material")
	}
	configuration.Certificates[0].Env["FIXTURE_EAB_FAIL"] = "true"
	if err := manager.New(configuration, logger).Renew(context.Background(), "example", false); err == nil {
		t.Fatal("fixture EAB subprocess failure was ignored")
	} else {
		var exitError interface{ ExitCode() int }
		if !errors.As(err, &exitError) || exitError.ExitCode() != 45 {
			t.Fatalf("process error chain lost: %v", err)
		}
	}
	assertEABOutput(t, stdout.String()+stderr.String(), hmacPath)
}
