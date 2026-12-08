package global

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfTLSMode(t *testing.T) {
	tests := []struct {
		name        string
		yaml        string
		wantEnabled bool
		wantErr     bool
	}{
		{name: "legacy plaintext", yaml: "listen: 6154\n", wantEnabled: false},
		{name: "legacy tls pair", yaml: "tls:\n  key: key.pem\n  crt: crt.pem\n", wantEnabled: true},
		{name: "partial key", yaml: "tls:\n  key: key.pem\n", wantErr: true},
		{name: "partial crt", yaml: "tls:\n  crt: crt.pem\n", wantErr: true},
		{name: "explicit enabled missing pair", yaml: "tls:\n  enabled: true\n", wantErr: true},
		{name: "explicit enabled partial", yaml: "tls:\n  enabled: true\n  key: key.pem\n", wantErr: true},
		{name: "explicit disabled", yaml: "tls:\n  enabled: false\n  key: key.pem\n  crt: crt.pem\n", wantEnabled: false},
		{name: "explicit disabled partial", yaml: "tls:\n  enabled: false\n  key: key.pem\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "server.yaml")
			if err := os.WriteFile(path, []byte("secret: 1234567890abcdef\n"+tt.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadConfWithError(path)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected TLS configuration error")
				}
				return
			}
			if err != nil {
				t.Fatalf("LoadConfWithError: %v", err)
			}
			got, err := cfg.TLSMode()
			if err != nil {
				t.Fatalf("TLSMode: %v", err)
			}
			if got != tt.wantEnabled {
				t.Fatalf("TLS enabled = %v, want %v", got, tt.wantEnabled)
			}
		})
	}
}

func TestTLSModeRejectsPartialPair(t *testing.T) {
	cfg := &Configure{TLSKey: "key.pem"}
	if _, err := cfg.TLSMode(); err == nil {
		t.Fatal("partial TLS pair was accepted")
	}
}

func TestLoadConfRejectsWeakOrMissingSecrets(t *testing.T) {
	tests := []struct {
		name string
		yaml string
	}{
		{name: "missing", yaml: "listen: 6154\n"},
		{name: "example default", yaml: "secret: 0123456789\n"},
		{name: "short global", yaml: "secret: too-short\n"},
		{name: "short client", yaml: "client_secrets:\n  client-1: too-short\n"},
		{name: "empty client id", yaml: "client_secrets:\n  \"\": 1234567890abcdef\n"},
		{name: "empty client secret", yaml: "client_secrets:\n  client-1: \"\"\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "server.yaml")
			if err := os.WriteFile(path, []byte(tt.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadConfWithError(path); err == nil {
				t.Fatal("weak or missing secret was accepted")
			}
		})
	}
}

func TestLoadConfAllowsUnusedWeakGlobalSecretWithClientSecrets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.yaml")
	data := `secret: 0123456789
client_secrets:
  client-1: 1234567890abcdef
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfWithError(path); err != nil {
		t.Fatalf("unused global secret blocked per-client credentials: %v", err)
	}
}

func TestLoadConfClientSecretsAndACL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.yaml")
	data := `client_secrets:
  client-1: 1234567890abcdef
  client-2: fedcba0987654321
allowed_targets:
  client-1: [client-2]
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfWithError(path)
	if err != nil {
		t.Fatalf("LoadConfWithError: %v", err)
	}
	if got := cfg.ClientSecrets["client-1"]; got != "1234567890abcdef" {
		t.Fatalf("client secret = %q", got)
	}
	targets := cfg.AllowedTargets["client-1"]
	if len(targets) != 1 || targets[0] != "client-2" {
		t.Fatalf("allowed targets = %v", targets)
	}
}
