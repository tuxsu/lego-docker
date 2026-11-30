package config

import (
	"maps"
	"slices"
)

func (configuration *Config) Snapshot() *Config {
	snapshot := *configuration
	snapshot.secrets = slices.Clone(configuration.secrets)
	snapshot.Defaults.CAs = slices.Clone(configuration.Defaults.CAs)
	snapshot.Defaults.Env = maps.Clone(configuration.Defaults.Env)
	snapshot.Certificates = slices.Clone(configuration.Certificates)
	for index := range snapshot.Certificates {
		policy := &snapshot.Certificates[index]
		policy.Domains = slices.Clone(policy.Domains)
		policy.Env = maps.Clone(policy.Env)
		policy.Deploy = slices.Clone(policy.Deploy)
		for targetIndex := range policy.Deploy {
			target := &policy.Deploy[targetIndex]
			target.Labels = maps.Clone(target.Labels)
			target.Files = maps.Clone(target.Files)
			target.Commands = slices.Clone(target.Commands)
			for commandIndex := range target.Commands {
				target.Commands[commandIndex] = slices.Clone(target.Commands[commandIndex])
			}
		}
	}
	return &snapshot
}
