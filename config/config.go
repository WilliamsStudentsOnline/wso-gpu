package config

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"

	"go.uber.org/zap"
	"gopkg.in/yaml.v2"
)

type Config struct {
	Env  string `yaml:"env"`
	Host string `yaml:"host"`
	Port int    `yaml:"port"`

	// both or neither; required outside development
	TLSCertFile string `yaml:"tls_cert_file"`
	TLSKeyFile  string `yaml:"tls_key_file"`

	SecretsFile string   `yaml:"secrets_file"`
	Secrets     *Secrets `yaml:"-"`

	// IPs or CIDRs; empty allows all
	AllowedIPs []string `yaml:"allowed_ips"`

	OllamaURL      string        `yaml:"ollama_url"`
	RequestTimeout time.Duration `yaml:"request_timeout"`

	DiningModel string `yaml:"dining_model"`
}

func (c *Config) IsDevelopment() bool { return c.Env == "development" }

func (c *Config) TLS() bool { return c.TLSCertFile != "" && c.TLSKeyFile != "" }

func (c *Config) Addr() string { return fmt.Sprintf("%s:%d", c.Host, c.Port) }

func (c *Config) Prefixes() ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(c.AllowedIPs))
	for _, s := range c.AllowedIPs {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("allowed_ips: %q is not an IP or CIDR", s)
		}
		out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
	}
	return out, nil
}

func LoadConfig(path string) (*Config, error) {
	cfg := &Config{Host: "127.0.0.1", Port: 8090, OllamaURL: "http://127.0.0.1:11434", RequestTimeout: 5 * time.Minute, DiningModel: "qwen3.5:4b-q4_K_M"}
	if err := decodeFile(path, cfg); err != nil {
		return nil, err
	}
	secrets, err := LoadSecrets(cfg.SecretsFile)
	if err != nil {
		return nil, err
	}
	cfg.Secrets = secrets
	if !cfg.IsDevelopment() && cfg.Secrets.Token == "" {
		return nil, errors.New("token is required outside development")
	}
	if (cfg.TLSCertFile == "") != (cfg.TLSKeyFile == "") {
		return nil, errors.New("set both tls_cert_file and tls_key_file, or neither")
	}
	if !cfg.IsDevelopment() && !cfg.TLS() {
		return nil, errors.New("tls is required outside development")
	}
	if _, err := cfg.Prefixes(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func NewLogger(cfg *Config) (*zap.SugaredLogger, error) {
	var l *zap.Logger
	var err error
	if cfg.IsDevelopment() {
		l, err = zap.NewDevelopment()
	} else {
		l, err = zap.NewProduction()
	}
	if err != nil {
		return nil, err
	}
	return l.Named("wso-gpu").Sugar(), nil
}

func decodeFile(path string, out any) error {
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := yaml.NewDecoder(f).Decode(out); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
