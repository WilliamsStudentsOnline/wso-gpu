package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadConfigRejectsHalfTLS(t *testing.T) {
	_, err := LoadConfig(writeConfig(t, "env: development\ntls_cert_file: /x.crt\n"))
	if err == nil || !strings.Contains(err.Error(), "tls_cert_file and tls_key_file") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadConfigTLS(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, "env: development\ntls_cert_file: /x.crt\ntls_key_file: /x.key\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.TLS() {
		t.Fatal("TLS() = false with both files set")
	}
	cfg, err = LoadConfig(writeConfig(t, "env: development\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TLS() {
		t.Fatal("TLS() = true with no files set")
	}
}

func TestLoadConfigRequiresTLSInProduction(t *testing.T) {
	dir := t.TempDir()
	secrets := filepath.Join(dir, "secrets.yaml")
	if err := os.WriteFile(secrets, []byte("token: t\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadConfig(writeConfig(t, "env: production\nsecrets_file: "+secrets+"\n"))
	if err == nil || !strings.Contains(err.Error(), "tls") {
		t.Fatalf("err = %v", err)
	}
}
