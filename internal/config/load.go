package config

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap/zapcore"
	"go.yaml.in/yaml/v3"
)

const maxConfigBytes = 1 << 20

var environmentReference = regexp.MustCompile(`\$\{([^}]*)\}`)

func readDocument(filename string) (*yaml.Node, error) {
	if filename == "" {
		filename = os.Getenv("CONFIG_FILE")
		if filename == "" {
			filename = DefaultPath
		}
	}
	file, err := os.Open(filename)
	if err != nil {
		return nil, safeFailure("open configuration file failed", err)
	}
	defer file.Close()
	source, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if err != nil || len(source) > maxConfigBytes {
		return nil, safeFailure("configuration cannot be read or exceeds 1 MiB", err)
	}
	var document yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(source))
	if err := decoder.Decode(&document); err != nil || len(document.Content) != 1 {
		return nil, safeFailure("invalid YAML configuration", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, safeFailure("configuration must contain one YAML document", err)
	}
	return &document, nil
}

func LoadLogLevel(filename, override string) (string, error) {
	level := precedence(override, os.Getenv("LOG_LEVEL"))
	if level == "" {
		document, err := readDocument(filename)
		if err != nil {
			return "", err
		}
		node := child(child(document.Content[0], "logging"), "level")
		level = "info"
		if node != nil {
			if err := expand(node); err != nil {
				return "", err
			}
			if node.Kind != yaml.ScalarNode || node.Tag != "!!str" {
				return "", fmt.Errorf("logging.level is invalid")
			}
			level = node.Value
		}
		var selected struct {
			Logging struct {
				Level string `yaml:"level"`
			} `yaml:"logging"`
		}
		if document.Content[0].Kind != yaml.MappingNode {
			return "", fmt.Errorf("logging configuration is invalid")
		}
		if err := document.Decode(&selected); err != nil {
			return "", safeFailure("logging configuration is invalid", err)
		}
	}
	if _, err := zapcore.ParseLevel(level); err != nil {
		return "", safeFailure("logging.level is invalid", err)
	}
	return level, nil
}

func Load(filename string, overrides Overrides) (*Config, error) {
	document, err := readDocument(filename)
	if err != nil {
		return nil, err
	}
	if err := expand(document); err != nil {
		return nil, err
	}
	expanded, err := yaml.Marshal(document)
	if err != nil {
		return nil, safeFailure("invalid YAML configuration", err)
	}
	configuration := &Config{
		Version:  1,
		Timezone: "UTC",
		Storage:  Storage{Path: "/data"},
		Scheduler: Scheduler{
			Cron: "0 0 * * *", RunOnStart: true, Concurrency: 2, Timeout: 10 * time.Minute,
			Retry: Retry{Enabled: true, InitialInterval: 30 * time.Second, MaxInterval: time.Hour, Multiplier: 2, Jitter: true},
		},
		Lego: Lego{Binary: "/usr/bin/lego"},
		Docker: Docker{
			Enabled: true, WatchEvents: true, APITimeout: 30 * time.Second, ExecTimeout: 2 * time.Minute,
			ReconnectInterval: 5 * time.Second, ReconcileInterval: 5 * time.Minute,
		},
		Logging: Logging{
			Level: "info", Format: "console", Color: "auto", TimeFormat: "RFC3339",
			LevelCase: "lower", Name: true, Stacktrace: "error", CommandOutput: true, MaxLineBytes: 4096,
		},
		Defaults: Defaults{
			KeyType: "ec256",
		},
	}
	strict := yaml.NewDecoder(bytes.NewReader(expanded))
	strict.KnownFields(true)
	if err := strict.Decode(configuration); err != nil {
		return nil, safeFailure("invalid configuration: unknown field or invalid value type", err)
	}
	configuration.Storage.Path = precedence(overrides.DataDir, os.Getenv("DATA_DIR"), configuration.Storage.Path)
	configuration.Logging.Level = precedence(overrides.LogLevel, os.Getenv("LOG_LEVEL"), configuration.Logging.Level)
	configuration.Logging.Format = precedence(overrides.LogFormat, os.Getenv("LOG_FORMAT"), configuration.Logging.Format)
	configuration.Timezone = precedence(os.Getenv("TZ"), configuration.Timezone)
	configuration.Docker.Host = precedence(configuration.Docker.Host, os.Getenv("DOCKER_HOST"), "unix:///var/run/docker.sock")
	if configuration.Logging.Format == "text" {
		configuration.Logging.Format = "console"
		configuration.Logging.Color = "never"
	}
	configuration.Defaults.KeyType = strings.ToLower(configuration.Defaults.KeyType)
	if err := validateDefaults(configuration.Defaults); err != nil {
		return nil, fmt.Errorf("defaults: %w", err)
	}
	if len(configuration.Defaults.CAs) == 0 {
		return nil, fmt.Errorf("defaults.cas must contain at least one CA profile")
	}
	secretSet := make(map[string]bool)
	profiles := make(map[string]CAProfile)
	for index, profile := range configuration.Defaults.CAs {
		if !safeName.MatchString(profile.Name) || profiles[profile.Name].Name != "" {
			return nil, fmt.Errorf("CA profile %d: invalid or duplicate name", index+1)
		}
		if err := validateCA(profile); err != nil {
			return nil, fmt.Errorf("CA profile %d: %w", index+1, err)
		}
		profileNode := child(child(document.Content[0], "defaults"), "cas").Content[index]
		profile.EAB, err = resolveEAB(profile.EAB, child(profileNode, "eab"), secretSet)
		if err != nil {
			return nil, fmt.Errorf("CA profile %d: %w", index+1, err)
		}
		profiles[profile.Name] = profile
	}
	certificates := child(document.Content[0], "certificates")
	for index := range configuration.Certificates {
		certificate := &configuration.Certificates[index]
		defaults := configuration.Defaults
		certificate.CA = precedence(certificate.CA, defaults.CAs[0].Name)
		profile, exists := profiles[certificate.CA]
		if !exists {
			return nil, fmt.Errorf("certificate %d: unknown CA profile", index+1)
		}
		certificate.Email = profile.Email
		certificate.Server = profile.Server
		certificate.accountIdentity = AccountIdentity{name: profile.Name, server: profile.Server, email: profile.Email}
		certificate.eab = profile.EAB
		certificate.KeyType = strings.ToLower(precedence(certificate.KeyType, defaults.KeyType))
		certificate.Cron = precedence(certificate.Cron, configuration.Scheduler.Cron)
		certificate.DNS = precedence(certificate.DNS, defaults.DNS)
		environment := make(map[string]string)
		if certificate.DNS == defaults.DNS {
			for key, value := range defaults.Env {
				environment[key] = value
			}
		}
		for key, value := range certificate.Env {
			if strings.HasSuffix(key, "_FILE") {
				delete(environment, strings.TrimSuffix(key, "_FILE"))
			} else {
				delete(environment, key+"_FILE")
			}
			environment[key] = value
		}
		certificate.Env = environment
		node := certificates.Content[index]
		if child(node, "renew_days") == nil {
			certificate.RenewDays = defaults.RenewDays
		}
		deploy := child(node, "deploy")
		for targetIndex := range certificate.Deploy {
			target := &certificate.Deploy[targetIndex]
			if target.Name == "" {
				target.Name = fmt.Sprintf("target-%d", targetIndex+1)
			}
			files := child(deploy.Content[targetIndex], "files")
			for kind, deployedFile := range target.Files {
				if child(child(files, kind), "mode") == nil {
					deployedFile.Mode = 0644
					if kind == "key" || kind == "pem" {
						deployedFile.Mode = 0600
					}
					target.Files[kind] = deployedFile
				}
			}
		}
	}
	if err := collectSecrets(configuration.Defaults.Env, secretSet); err != nil {
		return nil, err
	}
	for _, certificate := range configuration.Certificates {
		if err := collectSecrets(certificate.Env, secretSet); err != nil {
			return nil, err
		}
	}
	for value := range secretSet {
		configuration.secrets = append(configuration.secrets, value)
	}
	sort.Strings(configuration.secrets)
	if err := configuration.validate(); err != nil {
		return nil, err
	}
	return configuration, nil
}

func precedence(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func child(node *yaml.Node, key string) *yaml.Node {
	if node == nil {
		return nil
	}
	for index := 0; index+1 < len(node.Content); index += 2 {
		if node.Content[index].Value == key {
			return node.Content[index+1]
		}
	}
	return nil
}

func expand(node *yaml.Node) error {
	if node.Kind == yaml.AliasNode || node.Tag == "!!merge" || node.Tag == "!!null" {
		return fmt.Errorf("YAML aliases, merges, and null values are not supported")
	}
	if node.Kind == yaml.ScalarNode && node.Tag == "!!str" {
		var missing bool
		if strings.Contains(environmentReference.ReplaceAllString(node.Value, ""), "${") {
			return fmt.Errorf("configuration contains an invalid environment reference")
		}
		node.Value = environmentReference.ReplaceAllStringFunc(node.Value, func(reference string) string {
			name := reference[2 : len(reference)-1]
			value, exists := os.LookupEnv(name)
			if !exists || !environmentName.MatchString(name) {
				missing = true
			}
			return value
		})
		if missing {
			return fmt.Errorf("configuration references a missing environment variable")
		}
	}
	for index, content := range node.Content {
		if node.Kind == yaml.MappingNode && index%2 == 0 {
			if content.Tag == "!!merge" {
				return fmt.Errorf("YAML merge keys are not supported")
			}
			continue
		}
		if err := expand(content); err != nil {
			return err
		}
	}
	return nil
}
