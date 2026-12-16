package global

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfUsesLoopbackDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "client.yaml")
	data := `id: test
server: 127.0.0.1:6154
secret: strong-test-secret
dashboard:
  enabled: true
rules:
  - name: shell
    target: remote
    type: shell
`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := LoadConf(path)
	if cfg.DashboardListen != "127.0.0.1" {
		t.Fatalf("dashboard listen = %q, want 127.0.0.1", cfg.DashboardListen)
	}
	if len(cfg.Rules) != 1 || cfg.Rules[0].LocalAddr != "127.0.0.1" {
		t.Fatalf("rule local address was not defaulted: %+v", cfg.Rules)
	}
}

func TestLoadConfRejectsWeakSecret(t *testing.T) {
	for _, tt := range []struct {
		name string
		data string
	}{
		{name: "missing", data: "id: test\n"},
		{name: "default placeholder", data: "id: test\nsecret: 0123456789\n"},
		{name: "too short", data: "id: test\nsecret: short\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "client.yaml")
			if err := os.WriteFile(path, []byte(tt.data), 0600); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if recover() == nil {
					t.Fatal("weak secret was accepted")
				}
			}()
			LoadConf(path)
		})
	}
}

func TestLoadConfDashboardSecurityOptions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "client.yaml")
	data := `id: test
server: 127.0.0.1:6154
secret: strong-test-secret
dashboard:
  enabled: true
  listen: 127.0.0.1
  port: 18080
  token: "secret token"
  debug: true
  allowed_hosts:
    - chick.example
rules:
  - name: shell
    target: remote
    type: shell
`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := LoadConf(path)
	if cfg.DashboardToken != "secret token" || !cfg.DashboardDebug {
		t.Fatalf("dashboard security options not loaded: %+v", cfg)
	}
	if len(cfg.DashboardAllowedHosts) != 1 || cfg.DashboardAllowedHosts[0] != "chick.example" {
		t.Fatalf("allowed hosts = %#v", cfg.DashboardAllowedHosts)
	}
	if !cfg.Rules[0].Configured {
		t.Fatal("configured rule was not marked as static")
	}
}

func TestLoadConfAcceptsLegacyDashboardToken(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "client.yaml")
	data := "id: test\nsecret: strong-test-secret\ndashboard_token: legacy-token\ndashboard:\n  enabled: true\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if got := LoadConf(path).DashboardToken; got != "legacy-token" {
		t.Fatalf("dashboard token = %q, want legacy-token", got)
	}
}

func TestValidateWebSecurityRejectsUnauthenticatedNonLoopback(t *testing.T) {
	for _, tt := range []struct {
		name string
		cfg  *Configure
	}{
		{name: "dashboard wildcard", cfg: &Configure{DashboardEnabled: true, DashboardListen: "0.0.0.0"}},
		{name: "dashboard non-loopback", cfg: &Configure{DashboardEnabled: true, DashboardListen: "192.0.2.10"}},
		{name: "rule non-loopback", cfg: &Configure{Rules: []*Rule{{LocalAddr: "0.0.0.0"}}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.cfg.ValidateWebSecurity(); err == nil {
				t.Fatal("unauthenticated non-loopback listener accepted")
			}
		})
	}
	for _, cfg := range []*Configure{
		{DashboardEnabled: true, DashboardListen: "127.0.0.1"},
		{DashboardEnabled: true, DashboardListen: "0.0.0.0", DashboardToken: "secret"},
		{Rules: []*Rule{{LocalAddr: "127.0.0.1"}}},
	} {
		if err := cfg.ValidateWebSecurity(); err != nil {
			t.Fatalf("safe listener rejected: %v", err)
		}
	}
}

func TestDashboardURLIncludesToken(t *testing.T) {
	cfg := &Configure{
		DashboardEnabled: true,
		DashboardListen:  "127.0.0.1",
		DashboardPort:    18080,
		DashboardToken:   "a+b/c=",
	}
	raw := cfg.DashboardURL()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "http" || parsed.Host != "127.0.0.1:18080" {
		t.Fatalf("dashboard URL = %q", raw)
	}
	if got := parsed.Query().Get("token"); got != cfg.DashboardToken {
		t.Fatalf("URL token = %q, want %q", got, cfg.DashboardToken)
	}
	cfg.DashboardToken = ""
	if strings.Contains(cfg.DashboardURL(), "token=") {
		t.Fatal("empty token should not be added to the URL")
	}
}

func TestExampleConfigurationsUseLoopback(t *testing.T) {
	for _, name := range []string{
		"local.yaml", "rule.d/shell.yaml", "rule.d/vnc.yaml", "rule.d/code-server.yaml",
	} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("..", "..", "..", "conf", name))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "0.0.0.0") || strings.Contains(string(data), "[::]") {
				t.Fatalf("%s still exposes a non-loopback example listener", name)
			}
		})
	}
}

func TestLoadConfTLSDefaultsAndExplicitDisable(t *testing.T) {
	tests := []struct {
		name string
		ssl  string
		want bool
	}{
		{name: "omitted", ssl: "", want: false},
		{name: "explicit false", ssl: "ssl:\n  enabled: false\n  insecure: false\n", want: false},
		{name: "explicit true", ssl: "ssl:\n  enabled: true\n  insecure: false\n", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "client.yaml")
			data := "id: test\nsecret: strong-test-secret\ndashboard:\n  enabled: false\n" + tt.ssl
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if got := LoadConf(path).UseSSL; got != tt.want {
				t.Fatalf("UseSSL = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLoadConfSSLModeCompatibility(t *testing.T) {
	tests := []struct {
		name string
		ssl  string
		want SSLMode
	}{
		{name: "legacy enabled", ssl: "ssl:\n  enabled: true\n", want: SSLTLS},
		{name: "legacy disabled", ssl: "ssl:\n  enabled: false\n", want: SSLPlain},
		{name: "auto", ssl: "ssl:\n  mode: auto\n", want: SSLAuto},
		{name: "tls overrides enabled", ssl: "ssl:\n  mode: tls\n  enabled: false\n", want: SSLTLS},
		{name: "plain overrides enabled", ssl: "ssl:\n  mode: plain\n  enabled: true\n", want: SSLPlain},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "client.yaml")
			data := "id: test\nsecret: strong-test-secret\ndashboard:\n  enabled: false\n" + tt.ssl
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if got := LoadConf(path).SSLMode; got != tt.want {
				t.Fatalf("SSLMode = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadConfRejectsInvalidSSLMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.yaml")
	data := "id: test\nsecret: strong-test-secret\ndashboard:\n  enabled: false\nssl:\n  mode: sometimes\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("invalid SSL mode was accepted")
		}
	}()
	LoadConf(path)
}
