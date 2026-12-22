package manager_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/cli"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/manager"
)

func TestMain(tests *testing.M) {
	if os.Getenv("FIXTURE_PROCESS") == "lego" {
		os.Exit(legoFixture())
	}
	if os.Getenv("FIXTURE_PROCESS") == "hook" {
		os.Exit(cli.Execute(context.Background(), []string{"hook"}, os.Stdout, os.Stderr))
	}
	if os.Getenv("FIXTURE_PROCESS") == "cli" {
		if path := os.Getenv("FIXTURE_CLI_READY"); path != "" {
			if err := os.WriteFile(path, []byte("ready"), 0600); err != nil {
				os.Exit(41)
			}
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if path := os.Getenv("FIXTURE_CLI_STOP"); path != "" {
			go func() {
				for ctx.Err() == nil {
					if _, err := os.Stat(path); err == nil {
						cancel()
						return
					}
					time.Sleep(10 * time.Millisecond)
				}
			}()
		}
		os.Exit(cli.Execute(ctx, os.Args[1:], os.Stdout, os.Stderr))
	}
	if os.Getenv("FIXTURE_PROCESS") == "descendant" {
		for {
			_ = os.WriteFile(os.Getenv("FIXTURE_HEARTBEAT"), []byte(time.Now().String()), 0600)
			time.Sleep(25 * time.Millisecond)
		}
	}
	os.Exit(tests.Run())
}

func legoFixture() int {
	arguments := os.Args[1:]
	recovery := len(arguments) > 1 && arguments[0] == "accounts" && arguments[1] == "recover"
	if len(arguments) == 0 || (arguments[0] != "run" && !recovery) {
		return 21
	}
	options := make(map[string][]string)
	firstOption := 1
	if recovery {
		firstOption = 2
	}
	for index := firstOption; index < len(arguments); index++ {
		name := arguments[index]
		if name == "--accept-tos" || name == "--force-cert-domains" || name == "--renew-force" || name == "--eab" {
			options[name] = []string{"true"}
			continue
		}
		if index+1 == len(arguments) {
			return 22
		}
		index++
		options[name] = append(options[name], arguments[index])
	}
	if recovery {
		return accountRecoveryFixture(options, arguments)
	}
	if code := eabFixture(options); code != 0 {
		return code
	}
	expectedToken := os.Getenv("FIXTURE_EXPECT_DNS_TOKEN")
	if expectedToken == "" {
		expectedToken = "fixture-secret"
	}
	if os.Getenv("LEGO_RENEW_FORCE") != "" || os.Getenv("LEGO_CERT_NAME") != "" ||
		os.Getenv("CF_DNS_API_TOKEN") != expectedToken ||
		(len(options["--renew-force"]) != 0 && os.Getenv("FIXTURE_EXPECT_FORCE") != "true") {
		return 23
	}
	if len(options["--path"]) != 1 || len(options["--cert.name"]) != 1 ||
		len(options["--domains"]) != len(strings.Split(os.Getenv("MANAGER_DOMAINS"), ",")) ||
		options["--key-type"][0] != strings.ToUpper(os.Getenv("MANAGER_KEY_TYPE")) ||
		options["--cert.name"][0] != certificate.NativeName(os.Getenv("MANAGER_CERT_NAME"), os.Getenv("MANAGER_KEY_TYPE")) {
		return 24
	}
	trace := os.Getenv("FIXTURE_TRACE")
	record, err := os.OpenFile(trace, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return 25
	}
	_, writeError := record.Write([]byte("x"))
	if errors.Join(writeError, record.Close()) != nil {
		return 25
	}
	if err := os.WriteFile(trace+".args", []byte(strings.Join(arguments, "\n")), 0600); err != nil {
		return 25
	}
	if os.Getenv("FIXTURE_MODE") == "fail-before-account" {
		return 31
	}
	server, err := url.Parse(options["--server"][0])
	if err != nil {
		return 37
	}
	accountID := options["--email"][0]
	if len(options["--account-id"]) == 1 {
		accountID = options["--account-id"][0]
	}
	host := strings.NewReplacer(":", "_", "/", "_", "\\", "_").Replace(server.Host)
	account := filepath.Join(options["--path"][0], "accounts", host, accountID)
	if os.Getenv("FIXTURE_MODE") == "client-setup-error" {
		if os.Getenv("LEGO_LOG_FORMAT") != "json" || os.MkdirAll(filepath.Dir(account), 0700) != nil {
			return 37
		}
		fmt.Println(`{"level":"ERROR","msg":"Error","error":"registration: set up client: new client: get directory at 'https://fixture.invalid': unavailable"}`)
		return 1
	}
	accountFile := filepath.Join(account, "account.json")
	if _, err := os.Stat(accountFile); errors.Is(err, os.ErrNotExist) {
		if ready := os.Getenv("FIXTURE_ACCOUNT_READY"); ready != "" {
			if os.WriteFile(ready, []byte("ready"), 0600) != nil {
				return 37
			}
			for {
				if _, err := os.Stat(os.Getenv("FIXTURE_ACCOUNT_RELEASE")); err == nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		_, _, key, err := material(nil)
		if err != nil || os.MkdirAll(account, 0700) != nil {
			return 37
		}
		if os.WriteFile(filepath.Join(account, accountID+".key"), key, 0600) != nil ||
			os.WriteFile(accountFile, fixtureAccountRecord(options), 0600) != nil {
			return 37
		}
		registrations, err := os.OpenFile(trace+".registrations", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return 37
		}
		_, writeError := registrations.Write([]byte("r"))
		if errors.Join(writeError, registrations.Close()) != nil {
			return 37
		}
	}
	switch os.Getenv("FIXTURE_MODE") {
	case "setup-error-with-account":
		fmt.Println(`{"level":"ERROR","msg":"Error","error":"registration: set up client: unexpected account data"}`)
		return 1
	case "logging":
		return loggingFixture()
	case "fail-before":
		fmt.Fprintln(os.Stderr, "provider failed fixture-secret")
		return 31
	case "renew-skip":
		var resource struct {
			ID string `json:"id"`
		}
		path := filepath.Join(options["--path"][0], "certificates", options["--cert.name"][0]+".json")
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &resource) != nil || resource.ID != options["--cert.name"][0] {
			return 36
		}
		return 0
	case "wait":
		executable, _ := os.Executable()
		descendant := exec.Command(executable)
		descendant.Env = append(os.Environ(), "FIXTURE_PROCESS=descendant")
		if err := descendant.Start(); err != nil {
			return 35
		}
		for {
			time.Sleep(time.Second)
		}
	case "flood":
		var writers sync.WaitGroup
		for _, output := range []*os.File{os.Stdout, os.Stderr} {
			writers.Add(1)
			go func() {
				defer writers.Done()
				for line := 0; line < 100; line++ {
					fmt.Fprintln(output, strings.Repeat("x", 8192))
					if ready := os.Getenv("FIXTURE_FLOOD_READY"); ready != "" && output == os.Stdout && line == 0 {
						if err := os.WriteFile(ready, []byte("ready"), 0600); err != nil {
							os.Exit(38)
						}
					}
				}
			}()
		}
		writers.Wait()
	}
	native := filepath.Join(options["--path"][0], "certificates")
	if err := os.MkdirAll(native, 0700); err != nil {
		return 26
	}
	certificatePEM, issuerPEM, keyPEM, err := materialFor(options["--domains"], os.Getenv("MANAGER_KEY_TYPE"), nil)
	if err != nil {
		return 27
	}
	name := options["--cert.name"][0]
	for suffix, data := range map[string][]byte{".crt": append(certificatePEM, issuerPEM...), ".issuer.crt": issuerPEM, ".key": keyPEM} {
		if err := os.WriteFile(filepath.Join(native, name+suffix), data, 0600); err != nil {
			return 28
		}
	}
	fmt.Fprintln(os.Stdout, "normal output fixture-secret")
	fmt.Fprintln(os.Stderr, "normal diagnostic fixture-secret")
	if os.Getenv("FIXTURE_MODE") == "fail-after" {
		return 32
	}
	if os.Getenv("FIXTURE_MODE") == "hook" || os.Getenv("FIXTURE_MODE") == "hook-fail" {
		executable, err := os.Executable()
		if err != nil {
			return 33
		}
		hook := exec.Command(executable, "hook")
		hook.Env = append(os.Environ(),
			"FIXTURE_PROCESS=hook", "LEGO_HOOK_CERT_NAME="+name, "LEGO_HOOK_CERT_NAME_SANITIZED="+name,
			"LEGO_HOOK_ACCOUNT_SERVER="+options["--server"][0], "LEGO_HOOK_CERT_KEY_TYPE="+options["--key-type"][0],
			"LEGO_HOOK_CERT_DOMAINS="+strings.Join(options["--domains"], ","),
			"LEGO_HOOK_CERT_PATH="+filepath.Join(native, name+".crt"),
			"LEGO_HOOK_CERT_KEY_PATH="+filepath.Join(native, name+".key"),
			"LEGO_HOOK_ISSUER_CERT_PATH="+filepath.Join(native, name+".issuer.crt"),
		)
		if os.Getenv("FIXTURE_MODE") == "hook-fail" {
			hook.Env = append(hook.Env, "LEGO_HOOK_CERT_PATH="+filepath.Join(native, "untrusted.crt"))
		}
		if err := hook.Run(); err != nil {
			return 34
		}
	}
	return 0
}

func material(domains []string) ([]byte, []byte, []byte, error) {
	return materialFor(domains, "ec256", nil)
}

func materialFor(domains []string, keyType string, changeLeaf func(*x509.Certificate)) ([]byte, []byte, []byte, error) {
	issuerKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, nil, err
	}
	issuer := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Fixture CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	issuerDER, err := x509.CreateCertificate(rand.Reader, issuer, issuer, &issuerKey.PublicKey, issuerKey)
	if err != nil {
		return nil, nil, nil, err
	}
	var leafKey crypto.Signer
	switch keyType {
	case "rsa2048":
		leafKey, err = rsa.GenerateKey(rand.Reader, 2048)
	case "ec384":
		leafKey, err = ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	default:
		leafKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2), DNSNames: domains,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature,
	}
	if changeLeaf != nil {
		changeLeaf(leaf)
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, issuer, leafKey.Public(), issuerKey)
	if err != nil {
		return nil, nil, nil, err
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(leafKey)
	if err != nil {
		return nil, nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuerDER}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER}), nil
}

func TestInvalidNativeKeyWithChangedSANDoesNotTriggerIssuance(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	policy := configuration.Certificates[0]
	directory := filepath.Join(lego.NativePath(dataDirectory, policy), "certificates")
	if err := os.MkdirAll(directory, 0700); err != nil {
		test.Fatal(err)
	}
	certificatePEM, issuerPEM, _, err := material([]string{"old.example.com"})
	if err != nil {
		test.Fatal(err)
	}
	for suffix, data := range map[string][]byte{".crt": append(certificatePEM, issuerPEM...), ".key": []byte("corrupt")} {
		if err := os.WriteFile(filepath.Join(directory, certificate.NativeName(policy.Name, policy.KeyType)+suffix), data, 0600); err != nil {
			test.Fatal(err)
		}
	}
	if err := manager.New(configuration, nil).Issue(context.Background(), policy.Name); err == nil {
		test.Fatal("policy mismatch bypassed structural key validation")
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		test.Fatal("invalid material was silently reissued")
	}
}

func fixtureConfig(test *testing.T) (string, string, string) {
	test.Helper()
	for _, name := range []string{"CONFIG_FILE", "DATA_DIR", "LOG_LEVEL", "LOG_FORMAT", "TZ"} {
		test.Setenv(name, "")
	}
	directory := test.TempDir()
	executable, err := os.Executable()
	if err != nil {
		test.Fatal(err)
	}
	trace := filepath.Join(directory, "invocations")
	configuration := fmt.Sprintf(`
version: 1
storage: {path: %q}
lego: {binary: %q}
logging: {format: json}
docker: {enabled: false}
defaults: {cas: [{name: primary, email: admin@example.com, server: 'https://acme-v02.api.letsencrypt.org/directory'}], dns: cloudflare, key_type: ec256}
certificates:
  - name: example
    domains: [example.com, '*.example.com']
    env:
      FIXTURE_PROCESS: lego
      FIXTURE_TRACE: %q
      CF_DNS_API_TOKEN: fixture-secret
      LEGO_RENEW_FORCE: 'true'
      LEGO_CERT_NAME: hostile-configured-name
      MANAGER_CERT_NAME: hostile-configured-manager
      MANAGER_DATA_DIR: /hostile-data
`, filepath.Join(directory, "data"), executable, trace)
	filename := filepath.Join(directory, "config.yaml")
	if err := os.WriteFile(filename, []byte(configuration), 0600); err != nil {
		test.Fatal(err)
	}
	return filename, filepath.Join(directory, "data"), trace
}

func TestIssueExportsAndReusesNativeMaterialsWithoutResourceOrHookMetadata(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	test.Setenv("LEGO_RENEW_FORCE", "true")
	test.Setenv("LEGO_CERT_NAME", "hostile-name")
	test.Setenv("MANAGER_CERT_NAME", "hostile-manager")
	var stdout, stderr bytes.Buffer
	for attempt := 0; attempt < 2; attempt++ {
		code := cli.Execute(context.Background(), []string{"issue", "--no-deploy", "--config", filename}, &stdout, &stderr)
		if code != 0 {
			test.Fatalf("issue exit=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
		}
		for _, name := range []string{"cert.pem", "chain.pem", "fullchain.pem", "privkey.pem", "combined.pem"} {
			data, err := os.ReadFile(filepath.Join(dataDirectory, "certificates", "example", name))
			if err != nil || len(data) == 0 {
				test.Fatalf("missing %s: %v", name, err)
			}
		}
		if attempt == 0 {
			if err := os.Remove(filepath.Join(dataDirectory, "certificates", "example", "fullchain.pem")); err != nil {
				test.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dataDirectory, "state", "example", "certificate.json"), []byte("{broken"), 0600); err != nil {
				test.Fatal(err)
			}
		}
	}
	invocations, err := os.ReadFile(trace)
	if err != nil || string(invocations) != "x" {
		test.Fatalf("existing materials issued again: %q %v", invocations, err)
	}
	if strings.Contains(stdout.String()+stderr.String(), "fixture-secret") {
		test.Fatal("child output leaked credentials")
	}
	var state map[string]any
	data, err := os.ReadFile(filepath.Join(dataDirectory, "state", "example", "certificate.json"))
	if err != nil || json.Unmarshal(data, &state) != nil || state["schema_version"] != float64(2) {
		test.Fatalf("missing versioned certificate metadata: %s %v", data, err)
	}
}

func TestIncompleteNativeMaterialsAreNotAutomaticallyReissued(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	native := filepath.Join(lego.NativePath(dataDirectory, configuration.Certificates[0]), "certificates")
	if err := os.MkdirAll(native, 0700); err != nil {
		test.Fatal(err)
	}
	certificatePEM, issuerPEM, _, err := material(configuration.Certificates[0].Domains)
	if err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(native, "example.ec256.crt"), append(certificatePEM, issuerPEM...), 0600); err != nil {
		test.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := cli.Execute(context.Background(), []string{"issue", "--no-deploy", "--config", filename}, &stdout, &stderr); code == 0 {
		test.Fatal("incomplete native materials silently caused fresh issuance")
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		test.Fatal("Lego ran before incomplete native data was recovered")
	}
}

func TestIssueRecoversSavedCertificateAfterLegoFailure(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	test.Setenv("FIXTURE_MODE", "fail-after")
	var stdout, stderr bytes.Buffer
	if code := cli.Execute(context.Background(), []string{"issue", "--no-deploy", "--config", filename}, &stdout, &stderr); code != 0 {
		test.Fatalf("saved certificate was not recovered: %s", stderr.String())
	}
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	native := filepath.Join(lego.NativePath(dataDirectory, configuration.Certificates[0]), "certificates")
	for _, path := range []string{
		filepath.Join(native, "example.ec256.key"),
		filepath.Join(dataDirectory, "certificates", "example", "privkey.pem"),
		filepath.Join(dataDirectory, "state", "example", "certificate.json"),
	} {
		if err := os.WriteFile(path, []byte("interrupted"), 0600); err != nil {
			test.Fatal(err)
		}
	}
	snapshot, err := manager.New(configuration, nil).Snapshot(context.Background(), "example")
	if err != nil || len(snapshot.Files["privkey.pem"]) == 0 {
		test.Fatalf("single recovery copy did not restore interrupted outputs: %v", err)
	}
	if data, _ := os.ReadFile(trace); string(data) != "x" {
		test.Fatalf("recovery invoked Lego: %q", data)
	}
}

func TestPublicationFailureDoesNotInvokeLegoAgain(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	var stdout, stderr bytes.Buffer
	arguments := []string{"issue", "--no-deploy", "--config", filename}
	if cli.Execute(context.Background(), arguments, &stdout, &stderr) != 0 {
		test.Fatal(stderr.String())
	}
	path := filepath.Join(dataDirectory, "certificates", "example", "fullchain.pem")
	if err := os.Remove(path); err != nil {
		test.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		test.Fatal(err)
	}
	if cli.Execute(context.Background(), arguments, &stdout, &stderr) == 0 {
		test.Fatal("publication to a directory incorrectly succeeded")
	}
	if data, _ := os.ReadFile(trace); string(data) != "x" {
		test.Fatalf("publication failure invoked Lego again: %q", data)
	}
	if err := os.Remove(path); err != nil {
		test.Fatal(err)
	}
	if cli.Execute(context.Background(), arguments, &stdout, &stderr) != 0 {
		test.Fatal(stderr.String())
	}
}

func TestIssueReportsProcessStartErrorWithoutLeakingCredentialAndPreservesCause(test *testing.T) {
	filename, _, _ := fixtureConfig(test)
	data, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	executable, _ := os.Executable()
	missing := filepath.Join(test.TempDir(), "fixture-secret-missing.exe")
	data = bytes.Replace(data, []byte(fmt.Sprintf("%q", executable)), []byte(fmt.Sprintf("%q", missing)), 1)
	if err := os.WriteFile(filename, data, 0600); err != nil {
		test.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	command := cli.NewCommand()
	command.SetArgs([]string{"issue", "--no-deploy", "--config", filename})
	command.SetOut(&stdout)
	command.SetErr(&stderr)
	if err := command.ExecuteContext(context.Background()); !errors.Is(err, os.ErrNotExist) {
		test.Fatalf("process error lost its cause: %v", err)
	} else if strings.Contains(err.Error(), "fixture-secret") {
		test.Fatal("CLI business error exposes raw process path")
	}
	if code := cli.Execute(context.Background(), []string{"issue", "--no-deploy", "--config", filename}, &stdout, &stderr); code == 0 {
		test.Fatal("missing executable succeeded")
	}
	if strings.Contains(stdout.String()+stderr.String(), "fixture-secret") {
		test.Fatal("CLI fallback bypassed credential redaction")
	}
}

func TestHookCompletesWhileParentOwnsCertificateLock(test *testing.T) {
	filename, dataDirectory, _ := fixtureConfig(test)
	test.Setenv("FIXTURE_MODE", "hook")
	var stdout, stderr bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if code := cli.Execute(ctx, []string{"issue", "--no-deploy", "--config", filename}, &stdout, &stderr); code != 0 {
		test.Fatalf("hook did not complete under parent lock: %s", stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(dataDirectory, "state", "example", "hook.json"))
	var metadata map[string]any
	if err != nil || json.Unmarshal(data, &metadata) != nil || metadata["fingerprint"] == "" {
		test.Fatalf("hook metadata not recorded: %v", err)
	}
	if strings.Contains(string(data), "fixture-secret") || strings.Contains(string(data), "PRIVATE KEY") {
		test.Fatal("hook state contains secrets")
	}
}

func TestHookRejectsForeignIdentityAndPathsWithoutRawErrors(test *testing.T) {
	filename, dataDirectory, _ := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	policy := configuration.Certificates[0]
	directory := filepath.Join(lego.NativePath(dataDirectory, policy), "certificates")
	leaf, issuer, key, err := material(policy.Domains)
	if err != nil {
		test.Fatal(err)
	}
	seedNative(test, dataDirectory, policy, append(leaf, issuer...), issuer, key)
	for name, value := range map[string]string{
		"MANAGER_CERT_NAME": policy.Name, "MANAGER_DATA_DIR": dataDirectory, "MANAGER_SERVER": policy.Server,
		"MANAGER_ACCOUNT_ID": filepath.Base(lego.NativePath(dataDirectory, policy)),
		"MANAGER_CA_NAME":    policy.AccountIdentity().Name(), "MANAGER_CA_EMAIL": policy.AccountIdentity().Email(),
		"MANAGER_KEY_TYPE": policy.KeyType, "MANAGER_DOMAINS": strings.Join(policy.Domains, ","),
		"LEGO_HOOK_CERT_NAME":           certificate.NativeName(policy.Name, policy.KeyType),
		"LEGO_HOOK_CERT_NAME_SANITIZED": certificate.NativeName(policy.Name, policy.KeyType),
		"LEGO_HOOK_ACCOUNT_SERVER":      policy.Server, "LEGO_HOOK_CERT_KEY_TYPE": "EC256",
		"LEGO_HOOK_CERT_DOMAINS":     strings.Join(policy.Domains, ","),
		"LEGO_HOOK_CERT_PATH":        filepath.Join(directory, certificate.NativeName(policy.Name, policy.KeyType)+".crt"),
		"LEGO_HOOK_CERT_KEY_PATH":    filepath.Join(directory, certificate.NativeName(policy.Name, policy.KeyType)+".key"),
		"LEGO_HOOK_ISSUER_CERT_PATH": "", "LEGO_HOOK_CERT_PEM_PATH": "", "LEGO_HOOK_CERT_PFX_PATH": "",
	} {
		test.Setenv(name, value)
	}
	for _, scenario := range []struct{ variable, value string }{
		{"LEGO_HOOK_CERT_PATH", filepath.Join(test.TempDir(), "fixture-secret.crt")},
		{"LEGO_HOOK_CERT_PEM_PATH", filepath.Join(test.TempDir(), "fixture-secret.pem")},
		{"LEGO_HOOK_CERT_NAME", "../fixture-secret"},
		{"MANAGER_KEY_TYPE", "../../fixture-secret"},
		{"MANAGER_ACCOUNT_ID", strings.Repeat("0", 64)},
		{"MANAGER_CA_NAME", "other-fixture-secret"},
		{"LEGO_HOOK_CERT_DOMAINS", "other.example.com"},
	} {
		test.Run(scenario.variable, func(test *testing.T) {
			test.Setenv(scenario.variable, scenario.value)
			var stdout, stderr bytes.Buffer
			if cli.Execute(context.Background(), []string{"hook"}, &stdout, &stderr) == 0 {
				test.Fatal("foreign hook input accepted")
			}
			if strings.Contains(stdout.String()+stderr.String(), "fixture-secret") {
				test.Fatal("hook fallback leaked its raw input")
			}
		})
	}
	if _, err := os.Stat(filepath.Join(dataDirectory, "state", "example", "hook.json")); !os.IsNotExist(err) {
		test.Fatal("invalid hook created metadata")
	}
}

func TestIssueDrainsBothStreamsWithBoundedLogging(test *testing.T) {
	filename, _, _ := fixtureConfig(test)
	test.Setenv("FIXTURE_MODE", "flood")
	ready := filepath.Join(test.TempDir(), "flood-ready")
	test.Setenv("FIXTURE_FLOOD_READY", ready)
	var stdout, stderr bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if code := cli.Execute(ctx, []string{"issue", "--no-deploy", "--config", filename}, &stdout, &stderr); code != 0 {
		test.Fatalf("stream draining blocked: %s", stderr.String())
	}
	if stdout.Len()+stderr.Len() > 180<<10 || !strings.Contains(stdout.String(), `"truncated":true`) {
		test.Fatalf("stream output was not bounded: %d bytes", stdout.Len()+stderr.Len())
	}
	if data, err := os.ReadFile(ready); err != nil || string(data) != "ready" {
		test.Fatalf("fixture did not acknowledge its first flood write: %q %v", data, err)
	}
}

func TestIssueCancellationAndTimeoutStopDescendantsAndReleaseLock(test *testing.T) {
	for _, timeout := range []bool{false, true} {
		test.Run(fmt.Sprint("timeout=", timeout), func(test *testing.T) {
			filename, dataDirectory, _ := fixtureConfig(test)
			test.Setenv("FIXTURE_MODE", "wait")
			heartbeat := filepath.Join(test.TempDir(), "heartbeat")
			test.Setenv("FIXTURE_HEARTBEAT", heartbeat)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			normalTimeout := configuration.Scheduler.Timeout
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if timeout {
				configuration.Scheduler.Timeout = time.Second
			}
			result := make(chan error, 1)
			go func() { result <- manager.New(configuration, nil).Issue(ctx, "example") }()
			deadline := time.After(5 * time.Second)
			for {
				if _, err := os.Stat(heartbeat); err == nil {
					break
				}
				select {
				case <-deadline:
					cancel()
					test.Fatal("descendant never started")
				case <-time.After(10 * time.Millisecond):
				}
			}
			if !timeout {
				cancel()
			}
			select {
			case err := <-result:
				expected := context.Canceled
				if timeout {
					expected = context.DeadlineExceeded
				}
				if !errors.Is(err, expected) {
					test.Fatalf("wrong cancellation cause: %v", err)
				}
			case <-time.After(5 * time.Second):
				test.Fatal("cancelled process did not stop")
			}
			first, _ := os.ReadFile(heartbeat)
			time.Sleep(150 * time.Millisecond)
			second, _ := os.ReadFile(heartbeat)
			if !bytes.Equal(first, second) {
				test.Fatal("descendant survived certificate lock release")
			}
			test.Setenv("FIXTURE_MODE", "")
			configuration.Scheduler.Timeout = normalTimeout
			if err := manager.New(configuration, nil).Issue(context.Background(), "example"); err != nil {
				test.Fatalf("certificate lock was not released: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dataDirectory, "locks", "example.lock")); err != nil {
				test.Fatal("lock file was removed")
			}
		})
	}
}

func TestSnapshotValidatesNativeMaterialsAndNormalizesOutputs(test *testing.T) {
	for _, keyType := range []string{"ec256", "ec384", "rsa2048"} {
		test.Run(keyType, func(test *testing.T) {
			filename, dataDirectory, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			configuration.Certificates[0].KeyType = keyType
			policy := configuration.Certificates[0]
			leaf, issuer, key, err := materialFor(policy.Domains, keyType, nil)
			if err != nil {
				test.Fatal(err)
			}
			seedNative(test, dataDirectory, policy, append(leaf, issuer...), issuer, key)
			snapshot, err := manager.New(configuration, nil).Snapshot(context.Background(), policy.Name)
			if err != nil {
				test.Fatal(err)
			}
			if !bytes.Equal(snapshot.Files["cert.pem"], leaf) || !bytes.Equal(snapshot.Files["chain.pem"], issuer) ||
				!bytes.Equal(snapshot.Files["combined.pem"], append(append(bytes.Clone(leaf), issuer...), key...)) {
				test.Fatal("normalized certificate outputs differ or duplicate the issuer")
			}
			if len(snapshot.Metadata.Files) != 5 || snapshot.Metadata.KeyType != keyType || snapshot.Metadata.Fingerprint == "" {
				test.Fatal("certificate metadata is incomplete")
			}
			if _, err := os.Stat(trace); !os.IsNotExist(err) {
				test.Fatal("snapshot access invoked Lego")
			}
			if runtime.GOOS != "windows" {
				for name, mode := range map[string]os.FileMode{
					"cert.pem": 0644, "chain.pem": 0644, "fullchain.pem": 0644, "privkey.pem": 0600, "combined.pem": 0600,
				} {
					info, err := os.Stat(filepath.Join(dataDirectory, "certificates", policy.Name, name))
					if err != nil || info.Mode().Perm() != mode {
						test.Fatalf("wrong permissions for %s: %v", name, err)
					}
				}
			}
		})
	}
}

func seedNative(test *testing.T, dataDirectory string, policy config.Certificate, leaf, issuer, key []byte) {
	test.Helper()
	directory := filepath.Join(lego.NativePath(dataDirectory, policy), "certificates")
	if err := os.MkdirAll(directory, 0700); err != nil {
		test.Fatal(err)
	}
	for suffix, data := range map[string][]byte{".crt": leaf, ".issuer.crt": issuer, ".key": key} {
		if err := os.WriteFile(filepath.Join(directory, certificate.NativeName(policy.Name, policy.KeyType)+suffix), data, 0600); err != nil {
			test.Fatal(err)
		}
	}
}

func TestSnapshotRejectsInvalidMaterials(test *testing.T) {
	for _, scenario := range []string{"SAN", "extra SAN", "expired", "key type", "private key", "chain order", "chain signature", "missing issuer", "PEM garbage"} {
		test.Run(scenario, func(test *testing.T) {
			filename, dataDirectory, _ := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			policy := configuration.Certificates[0]
			leaf, issuer, key, err := materialFor(policy.Domains, policy.KeyType, func(leaf *x509.Certificate) {
				switch scenario {
				case "SAN":
					leaf.DNSNames = []string{"other.example.com"}
				case "extra SAN":
					leaf.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
				case "expired":
					leaf.NotBefore = time.Now().Add(-30 * time.Minute)
					leaf.NotAfter = time.Now().Add(-time.Minute)
				}
			})
			if err != nil {
				test.Fatal(err)
			}
			switch scenario {
			case "key type":
				configuration.Certificates[0].KeyType = "ec384"
				policy = configuration.Certificates[0]
			case "private key":
				_, _, key, err = material(policy.Domains)
			case "chain order":
				leaf = append(bytes.Clone(issuer), leaf...)
			case "chain signature":
				_, issuer, _, err = material(policy.Domains)
			case "missing issuer":
				issuer = nil
			case "PEM garbage":
				key = append([]byte("garbage\n"), key...)
			}
			if err != nil {
				test.Fatal(err)
			}
			seedNative(test, dataDirectory, policy, leaf, issuer, key)
			if _, err := manager.New(configuration, nil).Snapshot(context.Background(), policy.Name); err == nil {
				test.Fatalf("invalid %s accepted", scenario)
			}
		})
	}
}

func TestIssueIsolatesSelectedFailuresAndReusesAcrossProcesses(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	broken := configuration.Certificates[0]
	broken.Name = "broken"
	broken.Env = maps.Clone(broken.Env)
	broken.Env["FIXTURE_MODE"] = "fail-before"
	configuration.Certificates = append([]config.Certificate{broken}, configuration.Certificates...)
	worker := manager.New(configuration, nil)
	if err := worker.Issue(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "broken") {
		test.Fatal("selected failures were not aggregated")
	}
	if _, err := worker.Snapshot(context.Background(), "example"); err != nil {
		test.Fatalf("one failure prevented the other certificate: %v", err)
	}
	if err := worker.Issue(context.Background(), "example"); err != nil {
		test.Fatal(err)
	}
	executable, _ := os.Executable()
	command := exec.Command(executable, "issue", "--config", filename, "--name", "example")
	command.Env = append(os.Environ(), "FIXTURE_PROCESS=cli")
	if output, err := command.CombinedOutput(); err != nil {
		test.Fatalf("Docker-disabled process could not reuse existing snapshot: %v %s", err, output)
	}
	if data, _ := os.ReadFile(trace); string(data) != "xx" {
		test.Fatalf("name selection or reuse ran extra tasks: %q", data)
	}
	if _, err := os.Stat(filepath.Join(dataDirectory, "certificates", "broken", "privkey.pem")); !os.IsNotExist(err) {
		test.Fatal("failed task published certificate material")
	}
	if err := worker.Issue(context.Background(), "missing"); err == nil {
		test.Fatal("unknown certificate succeeded")
	}
}

func TestPolicyChangesPreservePreviousSnapshotAndIsolateNativeData(test *testing.T) {
	for _, change := range []string{"server", "key type", "SAN"} {
		test.Run(change, func(test *testing.T) {
			filename, dataDirectory, trace := fixtureConfig(test)
			configuration, err := config.Load(filename, config.Overrides{})
			if err != nil {
				test.Fatal(err)
			}
			worker := manager.New(configuration, nil)
			if err := worker.Issue(context.Background(), "example"); err != nil {
				test.Fatal(err)
			}
			oldPolicy := configuration.Certificates[0]
			oldNative := filepath.Join(lego.NativePath(dataDirectory, oldPolicy), certificate.NativeName(oldPolicy.Name, oldPolicy.KeyType))
			path := filepath.Join(dataDirectory, "certificates", "example", "combined.pem")
			before, _ := os.ReadFile(path)
			switch change {
			case "server":
				reloadFixtureServer(test, filename, configuration, "https://staging.example.com/directory")
			case "key type":
				configuration.Certificates[0].KeyType = "ec384"
			case "SAN":
				configuration.Certificates[0].Domains = []string{"other.example.com", "*.other.example.com"}
			}
			configuration.Certificates[0].Env["FIXTURE_MODE"] = "fail-before"
			worker = manager.New(configuration, nil)
			if err := worker.Issue(context.Background(), "example"); err == nil {
				test.Fatal("old policy snapshot satisfied new configuration")
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(before, after) {
				test.Fatal("failed policy change destroyed previous valid snapshot")
			}
			newPolicy := configuration.Certificates[0]
			if change != "SAN" && oldNative == filepath.Join(lego.NativePath(dataDirectory, newPolicy), certificate.NativeName(newPolicy.Name, newPolicy.KeyType)) {
				test.Fatal("native identity was not isolated")
			}
			if data, _ := os.ReadFile(trace); string(data) != "xx" {
				test.Fatalf("changed policy did not reach Lego once: %q", data)
			}
		})
	}
}

func TestUnknownStateSchemaRefusesIssuance(test *testing.T) {
	filename, dataDirectory, trace := fixtureConfig(test)
	configuration, err := config.Load(filename, config.Overrides{})
	if err != nil {
		test.Fatal(err)
	}
	path := filepath.Join(dataDirectory, "state", "example")
	if err := os.MkdirAll(path, 0700); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "certificate.json"), []byte(`{"schema_version":99}`), 0600); err != nil {
		test.Fatal(err)
	}
	if err := manager.New(configuration, nil).Issue(context.Background(), "example"); !errors.Is(err, certificate.ErrSchema) {
		test.Fatalf("unknown schema not preserved as error: %v", err)
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		test.Fatal("unsupported state was overwritten by issuance")
	}
}

func TestProviderEnvironmentOverridesAmbientValues(test *testing.T) {
	filename, _, _ := fixtureConfig(test)
	variable := "CF_DNS_API_TOKEN"
	if runtime.GOOS == "windows" {
		variable = strings.ToLower(variable)
	}
	test.Setenv(variable, "hostile-ambient-token")
	var stdout, stderr bytes.Buffer
	if cli.Execute(context.Background(), []string{"issue", "--no-deploy", "--config", filename}, &stdout, &stderr) != 0 {
		test.Fatalf("configured provider credential did not win: %s", stdout.String()+stderr.String())
	}
}

func TestNoDeploySkipsDockerAndHonorsDisabledCommandOutput(test *testing.T) {
	filename, _, _ := fixtureConfig(test)
	data, err := os.ReadFile(filename)
	if err != nil {
		test.Fatal(err)
	}
	data = bytes.Replace(data, []byte("docker: {enabled: false}"), []byte("docker: {enabled: true, host: 'unix:///unavailable-ticket03.sock'}"), 1)
	data = bytes.Replace(data, []byte("logging: {format: json}"), []byte("logging: {format: json, command_output: false}"), 1)
	if err := os.WriteFile(filename, data, 0600); err != nil {
		test.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if cli.Execute(context.Background(), []string{"issue", "--no-deploy", "--config", filename}, &stdout, &stderr) != 0 {
		test.Fatalf("no-deploy attempted Docker access: %s", stdout.String()+stderr.String())
	}
	for _, childMessage := range []string{"normal output", "normal diagnostic", `"stream":`} {
		if strings.Contains(stdout.String()+stderr.String(), childMessage) {
			test.Fatal("disabled command output was still logged")
		}
	}
}
