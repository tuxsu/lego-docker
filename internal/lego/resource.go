package lego

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tuxsu/lego-docker/internal/certificate"
	"github.com/tuxsu/lego-docker/internal/storage"
)

func PrepareRenewal(directory string, metadata certificate.Metadata) error {
	name := certificate.NativeName(metadata.Name, metadata.KeyType)
	path := filepath.Join(directory, name+".json")
	data, err := certificate.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return storage.WriteJSON(path, struct {
			ID      string   `json:"id"`
			Domains []string `json:"domains"`
			KeyType string   `json:"keyType"`
		}{name, metadata.Domains, strings.ToUpper(metadata.KeyType)})
	}
	if err != nil {
		return err
	}
	var resource struct {
		ID             string   `json:"id"`
		Domains        []string `json:"domains"`
		KeyType        string   `json:"keyType"`
		PreferredChain string   `json:"preferredChain"`
		Profile        string   `json:"profile"`
		CertURL        string   `json:"certUrl"`
		CertStableURL  string   `json:"certStableUrl"`
		Origin         string   `json:"origin"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&resource); err != nil {
		return fmt.Errorf("unsupported or invalid native resource: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("native resource contains trailing data")
	}
	slices.Sort(resource.Domains)
	if resource.ID != name || !slices.Equal(resource.Domains, metadata.Domains) ||
		strings.ToLower(resource.KeyType) != metadata.KeyType {
		return fmt.Errorf("native resource does not match validated materials")
	}
	return nil
}
