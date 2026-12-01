package config_test

import (
	"bytes"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/tuxsu/lego-docker/internal/config"
)

func TestSnapshotOwnsMutableConfiguration(test *testing.T) {
	original := &config.Config{
		Defaults: config.Defaults{
			CAs: []config.CAProfile{{Name: "primary", EAB: config.EAB{KID: "original-kid"}}},
			Env: map[string]string{"default": "original"},
		},
		Certificates: []config.Certificate{{
			Name: "example", Domains: []string{"example.com"}, Env: map[string]string{"certificate": "original"},
			Deploy: []config.Target{{
				Labels:   map[string]string{"app": "original"},
				Files:    map[string]config.File{"key": {Path: "/original"}},
				Commands: [][]string{{"original", "argument"}},
			}},
		}},
	}
	snapshot := original.Snapshot()
	before, err := yaml.Marshal(snapshot)
	if err != nil {
		test.Fatal(err)
	}
	original.Defaults.CAs[0].EAB.KID = "changed"
	original.Defaults.Env["default"] = "changed"
	original.Certificates[0].Name = "changed"
	original.Certificates[0].Domains[0] = "changed"
	original.Certificates[0].Env["certificate"] = "changed"
	original.Certificates[0].Deploy[0].Labels["app"] = "changed"
	original.Certificates[0].Deploy[0].Files["key"] = config.File{Path: "/changed"}
	original.Certificates[0].Deploy[0].Commands[0][0] = "changed"
	original.Certificates[0].Deploy[0].Commands = append(original.Certificates[0].Deploy[0].Commands, []string{"new"})
	after, err := yaml.Marshal(snapshot)
	if err != nil || !bytes.Equal(before, after) {
		test.Fatal("snapshot shares mutable data with its caller")
	}
}
