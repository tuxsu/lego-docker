package config

import (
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
		info, err := os.Lstat(value)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxSecretBytes {
			return fmt.Errorf("DNS credential file must be a readable regular file no larger than 64 KiB")
		}
		file, err := os.Open(value)
		if err != nil {
			return fmt.Errorf("DNS credential file cannot be opened")
		}
		openedInfo, statErr := file.Stat()
		if statErr != nil || !os.SameFile(info, openedInfo) {
			_ = file.Close()
			return fmt.Errorf("DNS credential file changed while opening")
		}
		contents, readErr := io.ReadAll(io.LimitReader(file, maxSecretBytes+1))
		closeErr := file.Close()
		if readErr != nil || closeErr != nil || len(contents) > maxSecretBytes {
			return fmt.Errorf("DNS credential file cannot be read within 64 KiB")
		}
		credential := strings.TrimSpace(string(contents))
		if credential == "" || strings.ContainsRune(credential, '\x00') {
			return fmt.Errorf("DNS credential file is empty or invalid")
		}
		secrets[credential] = true
		secrets[string(contents)] = true
	}
	return nil
}
