package config

import (
	"fmt"
	"strconv"
	"time"

	"go.yaml.in/yaml/v3"
)

const DefaultPath = "/config/config.yaml"

type Overrides struct {
	DataDir   string
	LogLevel  string
	LogFormat string
}

type Config struct {
	Version      int           `yaml:"version" json:"version"`
	Timezone     string        `yaml:"timezone" json:"timezone"`
	Storage      Storage       `yaml:"storage" json:"storage"`
	Scheduler    Scheduler     `yaml:"scheduler" json:"scheduler"`
	Lego         Lego          `yaml:"lego" json:"lego"`
	Docker       Docker        `yaml:"docker" json:"docker"`
	Logging      Logging       `yaml:"logging" json:"logging"`
	Defaults     Defaults      `yaml:"defaults" json:"-"`
	Certificates []Certificate `yaml:"certificates" json:"certificates"`
	secrets      []string
}

type Storage struct {
	Path string `yaml:"path" json:"path"`
}

type Scheduler struct {
	Cron        string        `yaml:"cron" json:"cron"`
	RunOnStart  bool          `yaml:"run_on_start" json:"run_on_start"`
	Concurrency int           `yaml:"concurrency" json:"concurrency"`
	Timeout     time.Duration `yaml:"timeout" json:"timeout"`
	Retry       Retry         `yaml:"retry" json:"retry"`
}

type Retry struct {
	Enabled         bool          `yaml:"enabled" json:"enabled"`
	InitialInterval time.Duration `yaml:"initial_interval" json:"initial_interval"`
	MaxInterval     time.Duration `yaml:"max_interval" json:"max_interval"`
	Multiplier      float64       `yaml:"multiplier" json:"multiplier"`
	Jitter          bool          `yaml:"jitter" json:"jitter"`
	MaxAttempts     int           `yaml:"max_attempts" json:"max_attempts"`
}

type Lego struct {
	Binary string `yaml:"binary" json:"binary"`
}

type Docker struct {
	Enabled           bool          `yaml:"enabled" json:"enabled"`
	WatchEvents       bool          `yaml:"watch_events" json:"watch_events"`
	Host              string        `yaml:"host" json:"host"`
	APITimeout        time.Duration `yaml:"api_timeout" json:"api_timeout"`
	ExecTimeout       time.Duration `yaml:"exec_timeout" json:"exec_timeout"`
	ReconnectInterval time.Duration `yaml:"reconnect_interval" json:"reconnect_interval"`
	ReconcileInterval time.Duration `yaml:"reconcile_interval" json:"reconcile_interval"`
}

type Logging struct {
	Level         string `yaml:"level" json:"level"`
	Format        string `yaml:"format" json:"format"`
	Color         string `yaml:"color" json:"color"`
	TimeFormat    string `yaml:"time_format" json:"time_format"`
	LevelCase     string `yaml:"level_case" json:"level_case"`
	Caller        bool   `yaml:"caller" json:"caller"`
	Name          bool   `yaml:"name" json:"name"`
	Stacktrace    string `yaml:"stacktrace" json:"stacktrace"`
	CommandOutput bool   `yaml:"command_output" json:"command_output"`
	MaxLineBytes  int    `yaml:"max_line_bytes" json:"max_line_bytes"`
}

type Defaults struct {
	CAs       []CAProfile       `yaml:"cas" json:"cas"`
	DNS       string            `yaml:"dns" json:"dns"`
	Env       map[string]string `yaml:"env" json:"-"`
	KeyType   string            `yaml:"key_type" json:"key_type"`
	RenewDays int               `yaml:"renew_days" json:"renew_days"`
}

type CAProfile struct {
	Name   string `yaml:"name" json:"name"`
	Server string `yaml:"server" json:"server"`
	Email  string `yaml:"email" json:"email"`
	EAB    EAB    `yaml:"eab" json:"-"`
}

type AccountIdentity struct {
	name   string
	server string
	email  string
}

func (identity AccountIdentity) Name() string   { return identity.name }
func (identity AccountIdentity) Server() string { return identity.server }
func (identity AccountIdentity) Email() string  { return identity.email }

type EAB struct {
	Enabled  bool   `yaml:"enabled" json:"-"`
	KID      string `yaml:"kid,omitempty" json:"-"`
	HMAC     string `yaml:"hmac,omitempty" json:"-"`
	KIDFile  string `yaml:"kid_file,omitempty" json:"-"`
	HMACFile string `yaml:"hmac_file,omitempty" json:"-"`
}

type Certificate struct {
	Name            string            `yaml:"name" json:"name"`
	Domains         []string          `yaml:"domains" json:"domains"`
	CA              string            `yaml:"ca" json:"ca"`
	Email           string            `yaml:"-" json:"email"`
	Server          string            `yaml:"-" json:"server"`
	DNS             string            `yaml:"dns" json:"dns"`
	Env             map[string]string `yaml:"env" json:"-"`
	KeyType         string            `yaml:"key_type" json:"key_type"`
	RenewDays       int               `yaml:"renew_days" json:"renew_days"`
	Cron            string            `yaml:"cron" json:"cron"`
	Deploy          []Target          `yaml:"deploy" json:"deploy"`
	accountIdentity AccountIdentity
	eab             EAB
}

func (certificate Certificate) EAB() EAB { return certificate.eab }

func (certificate Certificate) AccountIdentity() AccountIdentity {
	return certificate.accountIdentity
}

type Target struct {
	Name     string            `yaml:"name" json:"name"`
	Labels   map[string]string `yaml:"labels" json:"labels"`
	Files    map[string]File   `yaml:"files" json:"files"`
	Commands [][]string        `yaml:"commands" json:"-"`
	ExecUser string            `yaml:"exec_user" json:"exec_user"`
}

type File struct {
	Path string `yaml:"path" json:"path"`
	Mode Mode   `yaml:"mode" json:"mode"`
	UID  int    `yaml:"uid" json:"uid"`
	GID  int    `yaml:"gid" json:"gid"`
}

type Mode uint32

func (mode *Mode) UnmarshalYAML(node *yaml.Node) error {
	var value uint64
	var err error
	if node.Tag == "!!str" {
		value, err = strconv.ParseUint(node.Value, 8, 32)
	} else {
		err = node.Decode(&value)
	}
	if err != nil || value > 0777 {
		return fmt.Errorf("file mode must contain only permission bits")
	}
	*mode = Mode(value)
	return nil
}

func (configuration *Config) Secrets() []string {
	return append([]string(nil), configuration.secrets...)
}
