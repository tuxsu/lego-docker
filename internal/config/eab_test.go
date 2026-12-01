package config_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/tuxsu/lego-docker/internal/config"
)

func TestEABSourcesAreResolvedIntoCertificateSnapshot(t *testing.T) {
	cleanEnvironment(t)
	directory := t.TempDir()
	kidPath, hmacPath := filepath.Join(directory, "private-kid"), filepath.Join(directory, "private-hmac")
	for path, value := range map[string]string{kidPath: "mounted-kid\n", hmacPath: "c2VjcmV0\n"} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("EAB_TEST_KID", "mounted-kid")
	t.Setenv("EAB_TEST_HMAC", "c2VjcmV0")
	for _, sources := range []string{
		"kid: mounted-kid, hmac: c2VjcmV0",
		"kid: '${EAB_TEST_KID}', hmac: '${EAB_TEST_HMAC}'",
		"kid_file: '" + filepath.ToSlash(kidPath) + "', hmac_file: '" + filepath.ToSlash(hmacPath) + "'",
		"kid: '${EAB_TEST_KID}', hmac_file: '" + filepath.ToSlash(hmacPath) + "'",
		"kid_file: '" + filepath.ToSlash(kidPath) + "', hmac: c2VjcmV0",
		"kid: mounted-kid, hmac: c2VjcmV0LQ==",
	} {
		t.Run(sources, func(t *testing.T) {
			source := strings.Replace(namedCAConfig, "email: first@example.com}", "email: first@example.com, eab: {enabled: true, "+sources+"}}", 1)
			loaded, err := config.Load(writeConfig(t, source), config.Overrides{})
			if err != nil {
				t.Fatal(err)
			}
			credentials := loaded.Certificates[0].EAB()
			if !credentials.Enabled || credentials.KID != "mounted-kid" || credentials.HMAC == "" ||
				credentials.KIDFile != "" || credentials.HMACFile != "" {
				t.Fatal("selected CA credentials did not resolve")
			}
			if loaded.Certificates[1].EAB().Enabled {
				t.Fatal("credentials crossed CA profiles")
			}
			identity := loaded.Certificates[0].AccountIdentity()
			loaded.Defaults.CAs[0].EAB.KID = "mutated"
			if loaded.Certificates[0].EAB() != credentials || loaded.Certificates[0].AccountIdentity() != identity {
				t.Fatal("credential snapshot or identity changed after load")
			}
			if !slices.Contains(loaded.Secrets(), credentials.KID) || !slices.Contains(loaded.Secrets(), credentials.HMAC) {
				t.Fatal("effective credentials missing from redaction set")
			}
			if strings.Contains(sources, "kid_file") && !slices.Contains(loaded.Secrets(), filepath.ToSlash(kidPath)) {
				t.Fatal("secret source path missing from redaction set")
			}
			encoded, err := json.Marshal(loaded)
			if err != nil || strings.Contains(string(encoded), credentials.KID) || strings.Contains(string(encoded), credentials.HMAC) || strings.Contains(string(encoded), directory) {
				t.Fatal("credentials leaked through serialized configuration")
			}
		})
	}
}

func TestEABRejectsInvalidSourcesEvenForUnusedProfiles(t *testing.T) {
	cleanEnvironment(t)
	directory := t.TempDir()
	empty, huge, missing := filepath.Join(directory, "private-empty"), filepath.Join(directory, "private-huge"), filepath.Join(directory, "private-missing")
	for path, data := range map[string]string{empty: "\n  ", huge: strings.Repeat("x", 65537)} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(directory, "private-link")
	if err := os.Symlink(empty, link); err == nil {
		source := strings.Replace(namedCAConfig, "email: first@example.com}", "email: first@example.com, eab: {enabled: true, kid_file: '"+filepath.ToSlash(link)+"', hmac: c2VjcmV0}}", 1)
		if loaded, err := config.Load(writeConfig(t, source), config.Overrides{}); err == nil || loaded != nil {
			t.Fatal("symlink credential file accepted")
		}
	} else {
		t.Log("symlink creation unavailable on this host; EAB symlink case not executed")
	}
	t.Setenv("EAB_TEST_MISSING", "")
	if err := os.Unsetenv("EAB_TEST_MISSING"); err != nil {
		t.Fatal(err)
	}
	for name, fields := range map[string]string{
		"missing pair":             "enabled: true",
		"oversized kid":            "enabled: true, kid: '" + strings.Repeat("x", 65537) + "', hmac: c2VjcmV0",
		"missing hmac":             "enabled: true, kid: private-kid",
		"missing kid":              "enabled: true, hmac: c2VjcmV0",
		"empty":                    "enabled: true, kid: '', hmac: c2VjcmV0",
		"whitespace":               "enabled: true, kid: 'private kid', hmac: c2VjcmV0",
		"control":                  `enabled: true, kid: "private\u0000kid", hmac: c2VjcmV0`,
		"invalid hmac":             "enabled: true, kid: private-kid, hmac: '+invalid/'",
		"kid conflict":             "enabled: true, kid: private-kid, kid_file: '" + filepath.ToSlash(missing) + "', hmac: c2VjcmV0",
		"empty source conflict":    "enabled: true, kid: '', kid_file: '" + filepath.ToSlash(missing) + "', hmac: c2VjcmV0",
		"hmac conflict":            "enabled: true, kid: private-kid, hmac: c2VjcmV0, hmac_file: private-path",
		"disabled leftovers":       "enabled: false, kid: private-kid",
		"disabled empty leftovers": "enabled: false, hmac_file: ''",
		"missing env":              "enabled: true, kid: '${EAB_TEST_MISSING}', hmac: c2VjcmV0",
		"missing file":             "enabled: true, kid_file: '" + filepath.ToSlash(missing) + "', hmac: c2VjcmV0",
		"empty file":               "enabled: true, kid_file: '" + filepath.ToSlash(empty) + "', hmac: c2VjcmV0",
		"huge file":                "enabled: true, kid_file: '" + filepath.ToSlash(huge) + "', hmac: c2VjcmV0",
		"directory":                "enabled: true, kid_file: '" + filepath.ToSlash(directory) + "', hmac: c2VjcmV0",
	} {
		t.Run(name, func(t *testing.T) {
			source := strings.Replace(namedCAConfig, "email: first@example.com}", "email: first@example.com, eab: {"+fields+"}}", 1)
			source = strings.Replace(source, "- name: implicit", "- name: implicit\n    ca: second", 1)
			loaded, err := config.Load(writeConfig(t, source), config.Overrides{})
			if loaded != nil || err == nil {
				t.Fatal("invalid unused EAB profile accepted")
			}
			for _, secret := range []string{"private-kid", "private-path", directory, "+invalid/"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatal("credential error disclosed source or value")
				}
			}
			if name == "missing file" {
				var pathError *os.PathError
				if !errors.Is(err, os.ErrNotExist) || !errors.As(err, &pathError) {
					t.Fatal("safe error lost original filesystem cause")
				}
			}
		})
	}
}

func TestEABExampleLoadsWithoutContactingDirectory(t *testing.T) {
	cleanEnvironment(t)
	hmacPath := filepath.Join(t.TempDir(), "example-hmac")
	if err := os.WriteFile(hmacPath, []byte("c2VjcmV0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EAB_DIRECTORY", "http://127.0.0.1:1/not-contacted/directory")
	t.Setenv("EAB_EMAIL", "admin@example.com")
	t.Setenv("EAB_KID", "example-kid")
	t.Setenv("EAB_HMAC_FILE", hmacPath)
	t.Setenv("CF_TOKEN_COM", "example-com-token")
	t.Setenv("CF_TOKEN_NET", "example-net-token")
	loaded, err := config.Load("../../examples/eab.yaml", config.Overrides{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Certificates[0].EAB().Enabled || loaded.Certificates[0].EAB().HMAC != "c2VjcmV0" {
		t.Fatal("published example did not resolve EAB")
	}
	first, second := loaded.Certificates[0], loaded.Certificates[1]
	if first.AccountIdentity() != second.AccountIdentity() || first.KeyType == second.KeyType ||
		first.RenewDays == second.RenewDays || first.Env["CF_DNS_API_TOKEN"] == second.Env["CF_DNS_API_TOKEN"] {
		t.Fatal("published EAB example lost shared account or independent certificate policy")
	}
}

func TestEABYAMLSerializationOmitsAbsentSources(t *testing.T) {
	cleanEnvironment(t)
	for _, credentials := range []config.EAB{{}, {Enabled: true, KID: "mounted-kid", HMAC: "c2VjcmV0"}} {
		encoded, err := yaml.Marshal(credentials)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), "kid_file:") || strings.Contains(string(encoded), "hmac_file:") {
			t.Fatal("serialization invented conflicting file sources")
		}
		if !credentials.Enabled && (strings.Contains(string(encoded), "kid:") || strings.Contains(string(encoded), "hmac:")) {
			t.Fatal("serialization invented disabled EAB credential fields")
		}
		fields := strings.TrimSuffix(strings.ReplaceAll(string(encoded), "\n", ", "), ", ")
		source := strings.Replace(namedCAConfig, "email: first@example.com}", "email: first@example.com, eab: {"+fields+"}}", 1)
		loaded, err := config.Load(writeConfig(t, source), config.Overrides{})
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Certificates[0].EAB() != credentials {
			t.Fatal("serialization changed resolved EAB credentials")
		}
	}
}
