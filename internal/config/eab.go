package config

import (
	"encoding/base64"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

func resolveEAB(eab EAB, node *yaml.Node, secrets map[string]bool) (EAB, error) {
	if !eab.Enabled {
		for _, field := range []string{"kid", "hmac", "kid_file", "hmac_file"} {
			if child(node, field) != nil {
				return EAB{}, fmt.Errorf("disabled EAB must not contain credential fields")
			}
		}
		return EAB{}, nil
	}
	for _, source := range []struct {
		name  string
		value *string
		path  string
	}{{"kid", &eab.KID, eab.KIDFile}, {"hmac", &eab.HMAC, eab.HMACFile}} {
		direct, mounted := child(node, source.name) != nil, child(node, source.name+"_file") != nil
		if direct == mounted {
			return EAB{}, fmt.Errorf("EAB %s requires exactly one value or file source", source.name)
		}
		if mounted {
			secrets[source.path] = true
			contents, err := readSecretFile(source.path)
			if err != nil {
				return EAB{}, fmt.Errorf("EAB %s file: %w", source.name, err)
			}
			secrets[contents] = true
			*source.value = strings.TrimSpace(contents)
		}
	}
	for _, value := range []string{eab.KID, eab.HMAC} {
		if value == "" || len(value) > maxSecretBytes || !utf8.ValidString(value) ||
			strings.ContainsFunc(value, func(character rune) bool { return unicode.IsSpace(character) || unicode.IsControl(character) }) {
			return EAB{}, fmt.Errorf("EAB credentials must be nonempty and contain no whitespace or control characters")
		}
		secrets[value] = true
	}
	decoded, err := base64.RawURLEncoding.DecodeString(eab.HMAC)
	if err != nil {
		decoded, err = base64.URLEncoding.DecodeString(eab.HMAC)
	}
	if err != nil || len(decoded) == 0 {
		return EAB{}, safeFailure("EAB HMAC must be valid base64url", err)
	}
	return EAB{Enabled: true, KID: eab.KID, HMAC: eab.HMAC}, nil
}
