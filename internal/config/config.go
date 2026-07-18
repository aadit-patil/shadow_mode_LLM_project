package config

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server      ServerConfig      `yaml:"server"`
	Logging     LoggingConfig     `yaml:"logging"`
	Inference   InferenceConfig   `yaml:"inference"`
	PrimaryPool PrimaryPoolConfig `yaml:"primary_pool"`
	Shadow      ShadowConfig      `yaml:"shadow"`
	Postgres    PostgresConfig    `yaml:"postgres"`
	Eval        EvalConfig        `yaml:"eval"`
}

type ServerConfig struct {
	Addr string `yaml:"addr"`
}

// LoggingConfig controls console log style.
// format: "pretty" (human text + eval banners) or "json" (machine logs).
type LoggingConfig struct {
	Format string `yaml:"format"`
}

// InferenceConfig holds DigitalOcean Inference settings.
// Primary and candidate may use different model access keys.
type InferenceConfig struct {
	BaseURL              string `yaml:"base_url"`
	BearerToken          string `yaml:"bearer_token"`           // shared fallback
	PrimaryBearerToken   string `yaml:"primary_bearer_token"`   // preferred for primary
	CandidateBearerToken string `yaml:"candidate_bearer_token"` // preferred for candidate
	PrimaryModel         string `yaml:"primary_model"`
	CandidateModel       string `yaml:"candidate_model"`
	PrimaryTimeoutMs     int    `yaml:"primary_timeout_ms"`
	CandidateTimeoutMs   int    `yaml:"candidate_timeout_ms"`
}

func (c InferenceConfig) PrimaryToken() string {
	if strings.TrimSpace(c.PrimaryBearerToken) != "" {
		return c.PrimaryBearerToken
	}
	return c.BearerToken
}

func (c InferenceConfig) CandidateToken() string {
	if strings.TrimSpace(c.CandidateBearerToken) != "" {
		return c.CandidateBearerToken
	}
	return c.BearerToken
}

type PrimaryPoolConfig struct {
	Workers   int `yaml:"workers"`
	QueueSize int `yaml:"queue_size"`
}

type ShadowConfig struct {
	Enabled    bool    `yaml:"enabled"`
	SampleRate float64 `yaml:"sample_rate"`
	QueueSize  int     `yaml:"queue_size"`
	Workers    int     `yaml:"workers"`
	MaxRetries int     `yaml:"max_retries"`
}

type PostgresConfig struct {
	Enabled bool   `yaml:"enabled"`
	DSN     string `yaml:"dsn"`
}

// EvalConfig — Strategy 1 is basic output verification + structured logs.
// Postgres persistence is Strategy 2 and is optional / not required for now.
type EvalConfig struct {
	Strategy string `yaml:"strategy"`
	// Log both match and mismatch payloads for Strategy 1 (default: true).
	LogMatches    *bool  `yaml:"log_matches"`
	LogMismatches *bool  `yaml:"log_mismatches"`
	// Logging enabled overall; set false to silence eval payload logs (metrics still update).
	LogEnabled *bool `yaml:"log_enabled"`
	// Levels: debug | info | warn | error  (later: keep mismatches at warn/error, matches at debug)
	MatchLogLevel    string `yaml:"match_log_level"`
	MismatchLogLevel string `yaml:"mismatch_log_level"`
	// Pretty prints a multi-line primary vs candidate banner (Strategy 1).
	Pretty *bool `yaml:"pretty"`
}

func (e EvalConfig) PrettyEnabled() bool {
	if e.Pretty == nil {
		return true
	}
	return *e.Pretty
}

func (e EvalConfig) ShouldLogMatches() bool {
	if e.LogEnabled != nil && !*e.LogEnabled {
		return false
	}
	if e.LogMatches == nil {
		return true
	}
	return *e.LogMatches
}

func (e EvalConfig) ShouldLogMismatches() bool {
	if e.LogEnabled != nil && !*e.LogEnabled {
		return false
	}
	if e.LogMismatches == nil {
		return true
	}
	return *e.LogMismatches
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	expanded := os.ExpandEnv(string(data))

	var cfg Config
	if err := yaml.Unmarshal([]byte(expanded), &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Server.Addr == "" {
		c.Server.Addr = ":8080"
	}
	if c.Logging.Format == "" {
		c.Logging.Format = "pretty"
	}
	if c.Inference.BaseURL == "" {
		c.Inference.BaseURL = "https://inference.do-ai.run/v1"
	}
	if c.Inference.PrimaryTimeoutMs <= 0 {
		c.Inference.PrimaryTimeoutMs = 60000
	}
	if c.Inference.CandidateTimeoutMs <= 0 {
		c.Inference.CandidateTimeoutMs = 90000
	}
	if c.PrimaryPool.Workers <= 0 {
		c.PrimaryPool.Workers = 8
	}
	if c.PrimaryPool.QueueSize <= 0 {
		c.PrimaryPool.QueueSize = 64
	}
	if c.Shadow.QueueSize <= 0 {
		c.Shadow.QueueSize = 1024
	}
	if c.Shadow.Workers <= 0 {
		c.Shadow.Workers = 4
	}
	if c.Shadow.SampleRate < 0 {
		c.Shadow.SampleRate = 0
	}
	if c.Shadow.SampleRate > 1 {
		c.Shadow.SampleRate = 1
	}
	if c.Shadow.MaxRetries < 0 {
		c.Shadow.MaxRetries = 0
	}
	if c.Eval.Strategy == "" {
		c.Eval.Strategy = "output_verification"
	}
	if c.Eval.MatchLogLevel == "" {
		c.Eval.MatchLogLevel = "info"
	}
	if c.Eval.MismatchLogLevel == "" {
		c.Eval.MismatchLogLevel = "warn"
	}
}

func isUnsetToken(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return true
	}
	return strings.HasPrefix(v, "${") && strings.HasSuffix(v, "}")
}

func (c *Config) validate() error {
	if isUnsetToken(c.Inference.PrimaryToken()) {
		return fmt.Errorf("inference.primary_bearer_token (or bearer_token) is required")
	}
	if strings.TrimSpace(c.Inference.PrimaryModel) == "" {
		return fmt.Errorf("inference.primary_model is required")
	}
	// Candidate is only required while shadow mode is on.
	if c.Shadow.Enabled {
		if isUnsetToken(c.Inference.CandidateToken()) {
			return fmt.Errorf("inference.candidate_bearer_token (or bearer_token) is required when shadow.enabled=true")
		}
		if strings.TrimSpace(c.Inference.CandidateModel) == "" {
			return fmt.Errorf("inference.candidate_model is required when shadow.enabled=true")
		}
	}
	if c.Postgres.Enabled && strings.TrimSpace(c.Postgres.DSN) == "" {
		return fmt.Errorf("postgres.dsn is required when postgres.enabled=true")
	}
	switch strings.ToLower(strings.TrimSpace(c.Eval.Strategy)) {
	case "", "output_verification":
		// ok
	default:
		return fmt.Errorf("unsupported eval.strategy %q (supported: output_verification)", c.Eval.Strategy)
	}
	return nil
}
