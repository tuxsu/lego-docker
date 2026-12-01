package manager

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/lego"
	"github.com/tuxsu/lego-docker/internal/storage"
)

func RecordHook() error {
	policy := config.Certificate{
		Name: os.Getenv("MANAGER_CERT_NAME"), Server: os.Getenv("MANAGER_SERVER"),
		KeyType: os.Getenv("MANAGER_KEY_TYPE"), Domains: strings.Split(os.Getenv("MANAGER_DOMAINS"), ","),
	}
	root := os.Getenv("MANAGER_DATA_DIR")
	accountID := os.Getenv("MANAGER_ACCOUNT_ID")
	identity := certificate.CAIdentity{
		Name: os.Getenv("MANAGER_CA_NAME"), Server: policy.Server, Email: os.Getenv("MANAGER_CA_EMAIL"),
	}
	if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`).MatchString(policy.Name) || !filepath.IsAbs(root) ||
		accountID != lego.AccountID(identity) || identity.Name == "" || identity.Email == "" ||
		policy.Server == "" || policy.Domains[0] == "" ||
		!slices.Contains([]string{"ec256", "ec384", "rsa2048", "rsa3072", "rsa4096", "rsa8192"}, policy.KeyType) {
		return fmt.Errorf("hook requires a valid Manager task identity")
	}
	nativeName := certificate.NativeName(policy.Name, policy.KeyType)
	if os.Getenv("LEGO_HOOK_CERT_NAME") != nativeName ||
		os.Getenv("LEGO_HOOK_CERT_NAME_SANITIZED") != nativeName ||
		os.Getenv("LEGO_HOOK_ACCOUNT_SERVER") != policy.Server ||
		!strings.EqualFold(os.Getenv("LEGO_HOOK_CERT_KEY_TYPE"), policy.KeyType) {
		return fmt.Errorf("hook identity differs from Manager task")
	}
	actualDomains := strings.Split(os.Getenv("LEGO_HOOK_CERT_DOMAINS"), ",")
	expectedDomains := slices.Clone(policy.Domains)
	slices.Sort(actualDomains)
	slices.Sort(expectedDomains)
	if !slices.Equal(actualDomains, expectedDomains) {
		return fmt.Errorf("hook domains differ from Manager task")
	}
	directory := filepath.Join(root, "lego", accountID, "certificates")
	for variable, suffix := range map[string]string{
		"LEGO_HOOK_CERT_PATH": ".crt", "LEGO_HOOK_CERT_KEY_PATH": ".key", "LEGO_HOOK_ISSUER_CERT_PATH": ".issuer.crt",
		"LEGO_HOOK_CERT_PEM_PATH": ".pem", "LEGO_HOOK_CERT_PFX_PATH": ".pfx",
	} {
		path := os.Getenv(variable)
		if path == "" && variable != "LEGO_HOOK_CERT_PATH" && variable != "LEGO_HOOK_CERT_KEY_PATH" {
			continue
		}
		expected := filepath.Join(directory, nativeName+suffix)
		if !filepath.IsAbs(path) || filepath.Clean(path) != filepath.Clean(expected) {
			return fmt.Errorf("hook material path is outside the expected native identity")
		}
	}
	snapshot, err := certificate.ReadNative(directory, policy, time.Now())
	if err != nil {
		return err
	}
	snapshot.Metadata.CA = identity
	return storage.WriteJSON(filepath.Join(root, "state", policy.Name, "hook.json"), snapshot.Metadata)
}
