package config_test

import (
	"os"
	"strings"
	"testing"

	"github.com/tuxsu/lego-docker/internal/config"
)

const namedCAConfig = `
defaults:
  cas:
    - {name: first, server: 'https://ca.example/first/directory', email: first@example.com}
    - {name: second, server: 'https://ca.example/second/directory', email: second@example.com}
  dns: cloudflare
certificates:
  - name: implicit
    domains: [example.com, '*.example.com']
  - name: explicit
    domains: [other.example.com]
    ca: second
`

func TestNamedCASelectionFollowsCurrentOrder(t *testing.T) {
	cleanEnvironment(t)
	for _, reordered := range []bool{false, true} {
		source := namedCAConfig
		if reordered {
			source = strings.Replace(source,
				"    - {name: first, server: 'https://ca.example/first/directory', email: first@example.com}\n    - {name: second, server: 'https://ca.example/second/directory', email: second@example.com}",
				"    - {name: second, server: 'https://ca.example/second/directory', email: second@example.com}\n    - {name: first, server: 'https://ca.example/first/directory', email: first@example.com}", 1)
		}
		loaded, err := config.Load(writeConfig(t, source), config.Overrides{})
		if err != nil {
			t.Fatal(err)
		}
		wantServer, wantEmail := "https://ca.example/first/directory", "first@example.com"
		if reordered {
			wantServer, wantEmail = "https://ca.example/second/directory", "second@example.com"
		}
		implicit, explicit := loaded.Certificates[0], loaded.Certificates[1]
		if implicit.Server != wantServer || implicit.Email != wantEmail ||
			explicit.Server != "https://ca.example/second/directory" || explicit.Email != "second@example.com" {
			t.Fatal("CA selection did not follow explicit reference and current first profile")
		}
		if strings.Join(implicit.Domains, ",") != "example.com,*.example.com" {
			t.Fatal("CA selection changed the managed certificate SAN set")
		}
	}
}

func TestEnabledEABResolvesEvenForUnusedCA(t *testing.T) {
	cleanEnvironment(t)
	source := strings.Replace(namedCAConfig, "email: first@example.com}", "email: first@example.com, eab: {enabled: true, kid: sensitive-kid, hmac: c2VjcmV0}}", 1)
	source = strings.Replace(source, "- name: implicit", "- name: implicit\n    ca: second", 1)
	loaded, err := config.Load(writeConfig(t, source), config.Overrides{})
	if err != nil {
		t.Fatalf("valid enabled EAB must load without contacting a CA: %v", err)
	}
	secrets := strings.Join(loaded.Secrets(), "\n")
	if !strings.Contains(secrets, "sensitive-kid") || !strings.Contains(secrets, "c2VjcmV0") {
		t.Fatal("unused EAB credentials were not collected for redaction")
	}
}

func TestAccountIdentityIsAnImmutableConfigurationSnapshot(t *testing.T) {
	cleanEnvironment(t)
	loaded, err := config.Load(writeConfig(t, namedCAConfig), config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	certificate := &loaded.Certificates[0]
	identity := certificate.AccountIdentity()
	if identity.Name() != "first" || identity.Server() != "https://ca.example/first/directory" || identity.Email() != "first@example.com" {
		t.Fatal("account identity did not include the complete selected CA")
	}
	for name, replacement := range map[string]string{
		"name":   strings.Replace(namedCAConfig, "name: first,", "name: alias,", 1),
		"path":   strings.Replace(namedCAConfig, "/first/directory", "/another/directory", 1),
		"email":  strings.Replace(namedCAConfig, "first@example.com", "changed@example.com", 1),
		"policy": strings.Replace(namedCAConfig, "dns: cloudflare", "dns: route53\n  key_type: rsa4096\n  renew_days: 12\n  env: {AWS_ACCESS_KEY_ID: fixture-value}", 1),
	} {
		t.Run(name, func(t *testing.T) {
			other, err := config.Load(writeConfig(t, replacement), config.Overrides{})
			if err != nil {
				t.Fatal(err)
			}
			equal := other.Certificates[0].AccountIdentity() == identity
			if equal != (name == "policy") {
				t.Fatal("identity did not isolate name, full URL and email independently of certificate policy")
			}
		})
	}
	loaded.Defaults.CAs[0].Email = "mutated@example.com"
	certificate.Email = "also-mutated@example.com"
	certificate.CA = "mutated"
	if certificate.AccountIdentity() != identity {
		t.Fatal("effective identity changed after loading")
	}
}

func TestNamedCAConfigurationRejectsInvalidProfilesAndRemovedForms(t *testing.T) {
	cleanEnvironment(t)
	cases := map[string]string{
		"missing list":             "defaults: {dns: cloudflare}\ncertificates: [{name: primary, domains: [example.com]}]",
		"empty list":               "defaults: {cas: [], dns: cloudflare}\ncertificates: [{name: primary, domains: [example.com]}]",
		"duplicate name":           strings.Replace(namedCAConfig, "name: first,", "name: second,", 1),
		"unsafe name":              strings.Replace(namedCAConfig, "name: first,", "name: ../escape,", 1),
		"unknown selection":        strings.Replace(namedCAConfig, "ca: second", "ca: absent", 1),
		"email required":           strings.Replace(namedCAConfig, "email: first@example.com", "email: ''", 1),
		"invalid unused email":     strings.Replace(strings.Replace(namedCAConfig, "first@example.com", "invalid-email", 1), "- name: implicit", "- name: implicit\n    ca: second", 1),
		"display name email":       strings.Replace(namedCAConfig, "first@example.com", "Admin <first@example.com>", 1),
		"non HTTPS":                strings.Replace(namedCAConfig, "https://ca.example/first", "http://ca.example/first", 1),
		"missing host":             strings.Replace(namedCAConfig, "https://ca.example/first", "https:///first", 1),
		"embedded credentials":     strings.Replace(namedCAConfig, "https://ca.example/first", "https://user:sensitive-value@ca.example/first", 1),
		"query":                    strings.Replace(namedCAConfig, "/first/directory", "/first/directory?token=sensitive-value", 1),
		"fragment":                 strings.Replace(namedCAConfig, "/first/directory", "/first/directory#sensitive-value", 1),
		"unknown profile field":    strings.Replace(namedCAConfig, "email: first@example.com}", "email: first@example.com, register_url: sensitive-value}", 1),
		"old default email":        strings.Replace(namedCAConfig, "defaults:", "defaults:\n  email: sensitive-value", 1),
		"old default server":       strings.Replace(namedCAConfig, "defaults:", "defaults:\n  server: sensitive-value", 1),
		"old certificate email":    namedCAConfig + "    email: sensitive-value\n",
		"old certificate server":   namedCAConfig + "    server: sensitive-value\n",
		"certificate EAB override": namedCAConfig + "    eab: {enabled: false}\n",
		"EAB residual values":      strings.Replace(namedCAConfig, "email: first@example.com}", "email: first@example.com, eab: {enabled: false, kid: sensitive-value}}", 1),
		"EAB residual file":        strings.Replace(namedCAConfig, "email: first@example.com}", "email: first@example.com, eab: {enabled: false, hmac_file: sensitive-value}}", 1),
		"EAB unknown field":        strings.Replace(namedCAConfig, "email: first@example.com}", "email: first@example.com, eab: {typo: sensitive-value}}", 1),
		"EAB wrong type":           strings.Replace(namedCAConfig, "email: first@example.com}", "email: first@example.com, eab: {enabled: invalid}}", 1),
		"unused missing env":       strings.Replace(namedCAConfig, "first@example.com", "'${NAMED_CA_MISSING_ENV}'", 1),
	}
	t.Setenv("NAMED_CA_MISSING_ENV", "")
	if err := os.Unsetenv("NAMED_CA_MISSING_ENV"); err != nil {
		t.Fatal(err)
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			loaded, err := config.Load(writeConfig(t, source), config.Overrides{})
			if err == nil || loaded != nil || strings.Contains(err.Error(), "sensitive-value") {
				t.Fatalf("invalid configuration was accepted or unsafe: %v", err)
			}
		})
	}
}

func TestNamedCAEnvironmentExpansionIsDataAndPoliciesRemainIndependent(t *testing.T) {
	cleanEnvironment(t)
	t.Setenv("CA_EMAIL", "environment@example.com")
	t.Setenv("CA_DIRECTORY", "http://127.0.0.1:14000/full/directory")
	t.Setenv("DNS_CREDENTIAL", "secret\ncas: []")
	source := strings.Replace(namedCAConfig, "https://ca.example/first/directory", "${CA_DIRECTORY}", 1)
	source = strings.Replace(source, "first@example.com", "'${CA_EMAIL}'", 1)
	source = strings.Replace(source, "dns: cloudflare", "dns: cloudflare\n  key_type: rsa4096\n  renew_days: 30\n  env: {CF_DNS_API_TOKEN: '${DNS_CREDENTIAL}'}", 1)
	source = strings.Replace(source, "    ca: second", "    ca: second\n    dns: route53\n    key_type: EC384\n    renew_days: 0\n    cron: '15 1 * * *'\n    env: {AWS_ACCESS_KEY_ID: fixture-aws}", 1)
	loaded, err := config.Load(writeConfig(t, source), config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	implicit, explicit := loaded.Certificates[0], loaded.Certificates[1]
	if implicit.CA != "first" || implicit.Server != "http://127.0.0.1:14000/full/directory" ||
		implicit.Email != "environment@example.com" || implicit.KeyType != "rsa4096" || implicit.RenewDays != 30 ||
		implicit.Env["CF_DNS_API_TOKEN"] != "secret\ncas: []" || implicit.Cron != "0 0 * * *" {
		t.Fatal("default CA and non-CA inheritance were not preserved")
	}
	if explicit.CA != "second" || explicit.DNS != "route53" || explicit.KeyType != "ec384" ||
		explicit.RenewDays != 0 || explicit.Cron != "15 1 * * *" || len(explicit.Env) != 1 || explicit.Env["AWS_ACCESS_KEY_ID"] != "fixture-aws" {
		t.Fatal("explicit policy override or provider credential isolation was lost")
	}
}
