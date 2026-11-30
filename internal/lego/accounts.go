package lego

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"lego-manager/internal/certificate"
	"lego-manager/internal/config"
	"lego-manager/internal/storage"
)

type accountState struct {
	SchemaVersion int                    `json:"schema_version"`
	CA            certificate.CAIdentity `json:"ca"`
}

func prepareAccount(dataDirectory, directory string, policy config.Certificate) error {
	path := filepath.Join(dataDirectory, "state", "accounts", filepath.Base(directory)+".json")
	var state accountState
	err := storage.ReadJSON(path, &state)
	if err == nil {
		if state.SchemaVersion != 1 || state.CA != certificate.SelectedCA(policy) {
			return fmt.Errorf("account state identity or schema is unsupported; restore its backup")
		}
		return validateAccount(directory, policy)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("account state is invalid; restore its backup: %w", err)
	}
	if _, err := os.Lstat(filepath.Join(directory, "accounts")); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("unrecognized existing account data; restore matching account state or select a new CA identity")
	}
	materials, err := os.ReadDir(filepath.Join(directory, "certificates"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect prior account use: %w", err)
	}
	if len(materials) != 0 {
		return fmt.Errorf("existing certificate resources prove prior account use; restore its original account files and state")
	}
	return storage.WriteJSON(path, accountState{SchemaVersion: 1, CA: certificate.SelectedCA(policy)})
}

func validateAccount(directory string, policy config.Certificate) error {
	server, err := url.Parse(policy.AccountIdentity().Server())
	if err != nil {
		return fmt.Errorf("invalid account server")
	}
	host := strings.NewReplacer(":", "_", "/", "_", "\\", "_").Replace(server.Host)
	accountID := filepath.Base(directory)
	account := filepath.Join(directory, "accounts", host, accountID)
	if err := storage.EnsureDir(account); err != nil {
		return err
	}
	var record struct {
		Email        string `json:"email"`
		AccountID    string `json:"accountID"`
		Registration *struct {
			URI string `json:"uri"`
		} `json:"registration"`
	}
	if err := storage.ReadJSON(filepath.Join(account, "account.json"), &record); err != nil {
		return fmt.Errorf("shared account is unavailable; restore its original account files before retrying: %w", err)
	}
	if record.Email != policy.AccountIdentity().Email() || record.AccountID != accountID ||
		record.Registration == nil || record.Registration.URI == "" {
		return fmt.Errorf("shared account identity or registration is invalid; restore its original account files before retrying")
	}
	registration, err := url.Parse(record.Registration.URI)
	if err != nil || registration.Host == "" || (registration.Scheme != "https" && registration.Scheme != "http") {
		return fmt.Errorf("shared account registration is invalid; restore its original account files before retrying")
	}
	key, err := certificate.ReadFile(filepath.Join(account, accountID+".key"))
	if err != nil {
		return fmt.Errorf("shared account private key is unavailable; restore its original backup before retrying: %w", err)
	}
	block, rest := pem.Decode(key)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 || len(block.Headers) != 0 ||
		!bytes.HasPrefix(bytes.TrimSpace(key), []byte("-----BEGIN "+block.Type+"-----")) {
		return fmt.Errorf("shared account private key is invalid; restore its original backup before retrying")
	}
	var privateKey any
	switch block.Type {
	case "PRIVATE KEY":
		privateKey, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		privateKey, err = x509.ParseECPrivateKey(block.Bytes)
	case "RSA PRIVATE KEY":
		privateKey, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	default:
		err = fmt.Errorf("unsupported account key")
	}
	if rsaKey, ok := privateKey.(*rsa.PrivateKey); ok && err == nil {
		err = rsaKey.Validate()
	}
	if _, ok := privateKey.(crypto.Signer); err != nil || !ok {
		return fmt.Errorf("shared account private key is invalid; restore its original backup before retrying")
	}
	return nil
}
