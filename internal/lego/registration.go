package lego

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Only a complete final JSON diagnostic from before registration permits a retry.
type registrationOutput struct {
	data     []byte
	overflow bool
}

func (output *registrationOutput) Write(data []byte) (int, error) {
	if len(data) > (16<<10)-len(output.data) {
		output.overflow = true
	} else if !output.overflow {
		output.data = append(output.data, data...)
	}
	return len(data), nil
}

func (output *registrationOutput) clientSetupFailed() bool {
	if output.overflow {
		return false
	}
	data := bytes.TrimSpace(output.data)
	line := data[bytes.LastIndexByte(data, '\n')+1:]
	var event struct {
		Level string `json:"level"`
		Msg   string `json:"msg"`
		Error string `json:"error"`
	}
	return json.Unmarshal(line, &event) == nil && event.Level == "ERROR" && event.Msg == "Error" &&
		strings.HasPrefix(event.Error, "registration: set up client: ")
}

// Lego removes the account itself but leaves accounts/<host> behind.
func removeEmptyAccountParents(directory string) error {
	accounts := filepath.Join(directory, "accounts")
	info, err := os.Lstat(accounts)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("unexpected account storage at %s", accounts)
	}
	hosts, err := os.ReadDir(accounts)
	if err != nil {
		return err
	}
	if len(hosts) == 1 && hosts[0].IsDir() {
		if err := os.Remove(filepath.Join(accounts, hosts[0].Name())); err != nil {
			return err
		}
	}
	return os.Remove(accounts)
}
