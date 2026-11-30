package config

import (
	"fmt"
	"math"
	"net"
	"net/mail"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/robfig/cron/v3"
	"go.uber.org/zap/zapcore"
)

var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
var environmentName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var domainLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

func (configuration *Config) validate() error {
	if configuration.Version != 1 {
		return fmt.Errorf("configuration version must be 1")
	}
	if !dataPath(configuration.Storage.Path) {
		return fmt.Errorf("storage.path must be an absolute path without traversal")
	}
	if _, err := time.LoadLocation(configuration.Timezone); err != nil {
		return fmt.Errorf("timezone is invalid")
	}
	if configuration.Lego.Binary == "" || strings.ContainsAny(configuration.Lego.Binary, "\x00\r\n") {
		return fmt.Errorf("lego.binary must name an executable")
	}
	scheduler := configuration.Scheduler
	retry := scheduler.Retry
	if scheduler.Concurrency <= 0 || scheduler.Timeout <= 0 {
		return fmt.Errorf("scheduler concurrency and timeout must be positive")
	}
	if retry.InitialInterval <= 0 || retry.MaxInterval < retry.InitialInterval ||
		math.IsNaN(retry.Multiplier) || math.IsInf(retry.Multiplier, 0) || retry.Multiplier < 1 ||
		retry.MaxAttempts < 0 {
		return fmt.Errorf("scheduler retry settings are invalid")
	}
	if err := validateCron(scheduler.Cron); err != nil {
		return fmt.Errorf("scheduler: %w", err)
	}
	docker := configuration.Docker
	if docker.APITimeout <= 0 || docker.ExecTimeout <= 0 || docker.ReconnectInterval <= 0 || docker.ReconcileInterval <= 0 {
		return fmt.Errorf("docker timeouts and intervals must be positive")
	}
	if err := validateDockerHost(docker.Host); err != nil {
		return err
	}
	if err := configuration.Logging.Validate(); err != nil {
		return err
	}
	if len(configuration.Certificates) == 0 {
		return fmt.Errorf("at least one managed certificate is required")
	}
	names := make(map[string]bool)
	for index, certificate := range configuration.Certificates {
		if !safeName.MatchString(certificate.Name) || names[certificate.Name] {
			return fmt.Errorf("certificate %d: invalid or duplicate name", index+1)
		}
		names[certificate.Name] = true
		policy := Defaults{DNS: certificate.DNS, Env: certificate.Env, KeyType: certificate.KeyType, RenewDays: certificate.RenewDays}
		if certificate.DNS == "" {
			return fmt.Errorf("certificate %d: DNS provider is required", index+1)
		}
		if err := validateDefaults(policy); err != nil {
			return fmt.Errorf("certificate %d: %w", index+1, err)
		}
		if err := validateCron(certificate.Cron); err != nil {
			return fmt.Errorf("certificate %d: %w", index+1, err)
		}
		domains := make(map[string]bool)
		if len(certificate.Domains) == 0 {
			return fmt.Errorf("certificate %d: at least one domain is required", index+1)
		}
		for domainIndex, domain := range certificate.Domains {
			domain = strings.ToLower(strings.TrimSuffix(domain, "."))
			if !validDomain(domain) || domains[domain] {
				return fmt.Errorf("certificate %d: invalid or duplicate domain", index+1)
			}
			domains[domain] = true
			configuration.Certificates[index].Domains[domainIndex] = domain
		}
	}
	return validateTargets(configuration.Certificates)
}

func validateCA(profile CAProfile) error {
	if profile.EAB.Enabled {
		return fmt.Errorf("enabled EAB is unavailable until credential validation and issuance support are installed")
	}
	if profile.EAB.KID != "" || profile.EAB.HMAC != "" || profile.EAB.KIDFile != "" || profile.EAB.HMACFile != "" {
		return fmt.Errorf("disabled EAB must not contain credential fields")
	}
	address, err := mail.ParseAddress(profile.Email)
	if err != nil || address.Address != profile.Email {
		return fmt.Errorf("email is required and must be valid")
	}
	server, err := url.Parse(profile.Server)
	if err != nil || server.Hostname() == "" || server.User != nil || server.RawQuery != "" || server.Fragment != "" ||
		(server.Scheme != "https" && (server.Scheme != "http" || !loopback(server.Hostname()))) {
		return fmt.Errorf("server must be an HTTPS URL without credentials or a loopback HTTP URL")
	}
	return nil
}

func validateDefaults(defaults Defaults) error {
	switch defaults.KeyType {
	case "ec256", "ec384", "rsa2048", "rsa3072", "rsa4096", "rsa8192":
	default:
		return fmt.Errorf("key_type is invalid")
	}
	if defaults.RenewDays < 0 {
		return fmt.Errorf("renew_days must not be negative")
	}
	if defaults.DNS != "" && !safeName.MatchString(defaults.DNS) {
		return fmt.Errorf("DNS provider name is invalid")
	}
	for key, value := range defaults.Env {
		if !environmentName.MatchString(key) || strings.ContainsRune(value, '\x00') {
			return fmt.Errorf("DNS environment is invalid")
		}
	}
	return nil
}

func validateCron(expression string) error {
	if len(strings.Fields(expression)) != 5 {
		return fmt.Errorf("cron must contain exactly five fields")
	}
	if _, err := cronParser.Parse(expression); err != nil {
		return fmt.Errorf("cron is invalid")
	}
	return nil
}

func (options Logging) Validate() error {
	if _, err := zapcore.ParseLevel(options.Level); err != nil {
		return fmt.Errorf("logging.level is invalid")
	}
	if options.Format != "console" && options.Format != "json" && options.Format != "text" {
		return fmt.Errorf("logging.format is invalid")
	}
	if options.Color != "auto" && options.Color != "always" && options.Color != "never" {
		return fmt.Errorf("logging.color is invalid")
	}
	if options.LevelCase != "lower" && options.LevelCase != "upper" {
		return fmt.Errorf("logging.level_case is invalid")
	}
	if options.Stacktrace != "none" {
		if _, err := zapcore.ParseLevel(options.Stacktrace); err != nil {
			return fmt.Errorf("logging.stacktrace is invalid")
		}
	}
	if options.TimeFormat == "" || options.MaxLineBytes < 1 || options.MaxLineBytes > 1<<20 {
		return fmt.Errorf("logging time format or line limit is invalid")
	}
	return nil
}

func dataPath(value string) bool {
	if strings.ContainsAny(value, "\x00\r\n") {
		return false
	}
	for _, segment := range strings.Split(strings.ReplaceAll(value, `\`, "/"), "/") {
		if segment == ".." || segment == "." {
			return false
		}
	}
	return path.IsAbs(value) || filepath.IsAbs(value)
}

func validDomain(domain string) bool {
	domain = strings.TrimPrefix(domain, "*.")
	if len(domain) > 253 || !strings.Contains(domain, ".") {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if !domainLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func loopback(host string) bool {
	address := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || address != nil && address.IsLoopback()
}

func validateDockerHost(host string) error {
	endpoint, err := url.Parse(host)
	if err != nil || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return fmt.Errorf("docker.host is invalid or contains credentials")
	}
	switch endpoint.Scheme {
	case "unix", "npipe":
		if endpoint.Host == "" && endpoint.Path == "" {
			return fmt.Errorf("docker socket path is empty")
		}
	case "tcp":
		if endpoint.Hostname() == "" || endpoint.Path != "" {
			return fmt.Errorf("docker TCP host is invalid")
		}
		certPath := os.Getenv("DOCKER_CERT_PATH")
		verify := os.Getenv("DOCKER_TLS_VERIFY") != ""
		if certPath != "" && !verify || !loopback(endpoint.Hostname()) && (certPath == "" || !verify) {
			return fmt.Errorf("remote Docker TCP requires verified TLS and DOCKER_CERT_PATH")
		}
	default:
		return fmt.Errorf("docker.host scheme is unsupported")
	}
	return nil
}
