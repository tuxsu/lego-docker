package lego

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"go.uber.org/zap"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/config"
	"github.com/tuxsu/lego-docker/internal/storage"
)

type accountState struct {
	SchemaVersion int                    `json:"schema_version"`
	CA            certificate.CAIdentity `json:"ca"`
}

type accountRecord struct {
	Email        string `json:"email"`
	ID           string `json:"id"`
	Server       string `json:"server"`
	Registration *struct {
		URL    string `json:"accountURL"`
		Status string `json:"status"`
	} `json:"registration"`
}

func prepareAccount(ctx context.Context, binary, dataDirectory, directory string, policy config.Certificate, logger *zap.Logger) (bool, error) {
	path := filepath.Join(dataDirectory, "state", "accounts", filepath.Base(directory)+".json")
	var state accountState
	err := storage.ReadJSON(path, &state)
	if err == nil {
		if state.SchemaVersion != 1 || state.CA != certificate.SelectedCA(policy) {
			return false, fmt.Errorf("account state identity or schema is unsupported; restore its backup")
		}
		account, err := accountDirectory(directory, policy)
		if err != nil {
			return false, err
		}
		key, err := readAccountKey(filepath.Join(account, filepath.Base(directory)+".key"))
		if err != nil {
			return false, err
		}
		var record accountRecord
		err = storage.ReadJSON(filepath.Join(account, "account.json"), &record)
		var syntaxError *json.SyntaxError
		if errors.Is(err, os.ErrNotExist) || errors.As(err, &syntaxError) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return false, recoverAccount(ctx, binary, dataDirectory, directory, policy, logger, key)
		}
		if err != nil {
			return false, fmt.Errorf("shared account record is damaged; restore its original backup or explicitly select a new CA identity: %w", err)
		}
		if err := validateAccountIdentity(record, policy); err != nil {
			return false, err
		}
		if record.Registration == nil || record.Registration.URL == "" || record.Registration.Status == "" {
			return false, recoverAccount(ctx, binary, dataDirectory, directory, policy, logger, key)
		}
		return false, validateRegistration(record)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("account state is invalid; restore its backup: %w", err)
	}
	for _, name := range []string{"accounts", ".account-recovery"} {
		if _, err := os.Lstat(filepath.Join(directory, name)); !errors.Is(err, os.ErrNotExist) {
			return false, fmt.Errorf("unrecognized existing account data; restore matching account state or select a new CA identity")
		}
	}
	materials, err := os.ReadDir(filepath.Join(directory, "certificates"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("inspect prior account use: %w", err)
	}
	if len(materials) != 0 {
		return false, fmt.Errorf("existing certificate resources prove prior account use; restore its original account files and state")
	}
	return true, storage.WriteJSON(path, accountState{SchemaVersion: 1, CA: certificate.SelectedCA(policy)})
}

func accountDirectory(directory string, policy config.Certificate) (string, error) {
	server, err := url.Parse(policy.AccountIdentity().Server())
	if err != nil {
		return "", fmt.Errorf("invalid account server")
	}
	host := strings.NewReplacer(":", "_", "/", "_", "\\", "_").Replace(server.Host)
	accountID := AccountID(certificate.SelectedCA(policy))
	account := filepath.Join(directory, "accounts", host, accountID)
	if err := storage.EnsureDir(account); err != nil {
		return "", err
	}
	return account, nil
}

func validateAccount(directory string, policy config.Certificate) error {
	account, err := accountDirectory(directory, policy)
	if err != nil {
		return err
	}
	var record accountRecord
	if err := storage.ReadJSON(filepath.Join(account, "account.json"), &record); err != nil {
		return fmt.Errorf("shared account is unavailable; restore its original account files before retrying: %w", err)
	}
	if err := validateAccountIdentity(record, policy); err != nil {
		return err
	}
	if err := validateRegistration(record); err != nil {
		return err
	}
	_, err = readAccountKey(filepath.Join(account, AccountID(certificate.SelectedCA(policy))+".key"))
	return err
}

func validateAccountIdentity(record accountRecord, policy config.Certificate) error {
	if record.Email != policy.AccountIdentity().Email() || record.ID != AccountID(certificate.SelectedCA(policy)) ||
		record.Server != policy.AccountIdentity().Server() {
		return fmt.Errorf("shared account identity is invalid; restore its original backup or explicitly select a new CA identity")
	}
	return nil
}

func validateRegistration(record accountRecord) error {
	if record.Registration == nil || record.Registration.Status != "valid" {
		return fmt.Errorf("shared account registration is invalid; restore its original backup or explicitly select a new CA identity")
	}
	registration, err := url.Parse(record.Registration.URL)
	if err != nil || registration.Host == "" || (registration.Scheme != "https" && registration.Scheme != "http") {
		return fmt.Errorf("shared account registration is invalid; restore its original account files before retrying")
	}
	return nil
}

func readAccountKey(path string) (crypto.Signer, error) {
	key, err := certificate.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("shared account private key is unavailable; restore its original backup or explicitly select a new CA identity: %w", err)
	}
	block, rest := pem.Decode(key)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 || len(block.Headers) != 0 ||
		!bytes.HasPrefix(bytes.TrimSpace(key), []byte("-----BEGIN "+block.Type+"-----")) {
		return nil, fmt.Errorf("shared account private key is invalid; restore its original backup or explicitly select a new CA identity")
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
	signer, ok := privateKey.(crypto.Signer)
	if err != nil || !ok {
		return nil, fmt.Errorf("shared account private key is invalid; restore its original backup or explicitly select a new CA identity")
	}
	return signer, nil
}

func recoverAccount(ctx context.Context, binary, dataDirectory, directory string, policy config.Certificate, logger *zap.Logger, key crypto.Signer) error {
	account, err := accountDirectory(directory, policy)
	if err != nil {
		return err
	}
	accountID := filepath.Base(directory)
	recovery := filepath.Join(directory, ".account-recovery", accountID)
	recoveredAccount, err := accountDirectory(recovery, policy)
	if err != nil {
		return err
	}
	for _, name := range []string{"account.json", accountID + ".key"} {
		info, err := os.Lstat(filepath.Join(recoveredAccount, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && !info.Mode().IsRegular() {
			return fmt.Errorf("account recovery target is not a regular file; restore its original backup")
		}
	}
	validate := func() error {
		if err := validateAccount(recovery, policy); err != nil {
			return err
		}
		recoveredKey, err := readAccountKey(filepath.Join(recoveredAccount, accountID+".key"))
		if err != nil {
			return err
		}
		expected, err := x509.MarshalPKIXPublicKey(key.Public())
		if err != nil {
			return err
		}
		actual, err := x509.MarshalPKIXPublicKey(recoveredKey.Public())
		if err != nil {
			return err
		}
		if !bytes.Equal(expected, actual) {
			return fmt.Errorf("account recovery returned a replacement key; restore the original backup")
		}
		return nil
	}
	if err := validate(); err != nil {
		arguments := []string{"accounts", "recover", "--path", recovery, "--server", policy.AccountIdentity().Server(),
			"--email", policy.AccountIdentity().Email(), "--account-id", accountID,
			"--private-key", filepath.Join(account, accountID+".key")}
		_, processErr := execute(ctx, binary, dataDirectory, policy, logger, arguments, "Y\n", false)
		if ctx.Err() != nil {
			return errors.Join(ctx.Err(), processErr)
		}
		if err := validate(); err != nil {
			return errors.Join(fmt.Errorf("shared account recovery failed; restore its original backup or explicitly select a new CA identity: %w", err), processErr)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path := filepath.Join(account, "account.json")
	original, err := certificate.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		backup := filepath.Join(account, "account.json.recovery")
		if info, err := os.Lstat(backup); errors.Is(err, os.ErrNotExist) {
			if err := storage.WriteFile(backup, original, 0600); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if !info.Mode().IsRegular() {
			return fmt.Errorf("account recovery evidence is not a regular file; restore its original backup")
		}
	}
	recovered, err := certificate.ReadFile(filepath.Join(recoveredAccount, "account.json"))
	if err != nil {
		return err
	}
	return storage.WriteFile(path, recovered, 0600)
}
