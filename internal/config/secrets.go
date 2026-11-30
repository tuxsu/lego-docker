package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const maxSecretBytes = 64 << 10

func collectSecrets(environment map[string]string, secrets map[string]bool) error {
	for key, value := range environment {
		if value == "" {
			return fmt.Errorf("DNS credential values must not be empty")
		}
		if !strings.HasSuffix(key, "_FILE") {
			secrets[value] = true
			continue
		}
		if _, exists := environment[strings.TrimSuffix(key, "_FILE")]; exists {
			return fmt.Errorf("DNS credential and file credential cannot both be set")
		}
		secrets[value] = true
		contents, err := readSecretFile(value)
		if err != nil {
			return fmt.Errorf("DNS credential file: %w", err)
		}
		credential := strings.TrimSpace(contents)
		secrets[credential] = true
		secrets[contents] = true
	}
	return nil
}

func readSecretFile(path string) (string, error) {
	if path == "" || strings.ContainsAny(path, "\x00\r\n") {
		return "", fmt.Errorf("credential file path is empty or invalid")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxSecretBytes {
		return "", safeFailure("credential file must be a readable regular file no larger than 64 KiB", err)
	}
	file, err := os.Open(path)
	if err != nil {
		return "", safeFailure("credential file cannot be opened", err)
	}
	openedInfo, statErr := file.Stat()
	if statErr != nil || !os.SameFile(info, openedInfo) {
		_ = file.Close()
		return "", safeFailure("credential file changed while opening", statErr)
	}
	contents, readErr := io.ReadAll(io.LimitReader(file, maxSecretBytes+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil || len(contents) > maxSecretBytes {
		return "", safeFailure("credential file cannot be read within 64 KiB", errors.Join(readErr, closeErr))
	}
	if strings.TrimSpace(string(contents)) == "" || strings.ContainsRune(string(contents), '\x00') {
		return "", fmt.Errorf("credential file is empty or invalid")
	}
	return string(contents), nil
}
