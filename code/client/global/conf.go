package global

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lwch/runtime"
	"github.com/lwch/yaml"
	"org.mutantcat.chickreomte/code/hash"
	"org.mutantcat.chickreomte/code/utils"
)

// Rule rule config
type Rule struct {
	Name      string `yaml:"name"`
	Target    string `yaml:"target"`
	Type      string `yaml:"type"`
	LocalAddr string `yaml:"local_addr"`
	LocalPort uint16 `yaml:"local_port"`
	// shell
	Exec string   `yaml:"exec"`
	Env  []string `yaml:"env"`
	// vnc
	Fps uint32 `yaml:"fps"`
	// Web entry security. Token and AllowedHosts inherit the dashboard values
	// for configured rules when they are not set on the rule itself.
	Token        string   `yaml:"token,omitempty"`
	AllowedHosts []string `yaml:"allowed_hosts,omitempty"`
	// Configured is set by LoadConf. Rules created from remote requests leave
	// it false and are managed as dynamic rules.
	Configured bool `yaml:"-"`
}

// SSLMode selects the client transport protocol.
type SSLMode string

const (
	SSLAuto  SSLMode = "auto"
	SSLTLS   SSLMode = "tls"
	SSLPlain SSLMode = "plain"
)

// Configure client configure
type Configure struct {
	ID                    string
	Server                string
	UseSSL                bool
	SSLMode               SSLMode
	SSLInsecure           bool
	Hasher                *hash.Hasher
	Links                 int
	LogDir                string
	LogSize               utils.Bytes
	LogRotate             int
	ReadTimeout           time.Duration
	WriteTimeout          time.Duration
	DashboardEnabled      bool
	DashboardListen       string
	DashboardPort         uint16
	DashboardToken        string
	DashboardDebug        bool
	DashboardAllowedHosts []string
	Rules                 []*Rule
	CodeDir               string
}

// LoadConf load configure file
func LoadConf(dir string) *Configure {
	var cfg struct {
		ID             string `yaml:"id"`
		Server         string `yaml:"server"`
		Secret         string `yaml:"secret"`
		DashboardToken string `yaml:"dashboard_token"`
		SSL            struct {
			Enabled  bool   `yaml:"enabled"`
			Insecure bool   `yaml:"insecure"`
			Mode     string `yaml:"mode"`
		} `yaml:"ssl"`
		Link struct {
			ReadTimeout  time.Duration `yaml:"read_timeout"`
			WriteTimeout time.Duration `yaml:"write_timeout"`
		} `yaml:"link"`
		Log struct {
			Dir    string      `yaml:"dir"`
			Size   utils.Bytes `yaml:"size"`
			Rotate int         `yaml:"rotate"`
		} `yaml:"log"`
		Dashboard struct {
			Enabled      bool     `yaml:"enabled"`
			Listen       string   `yaml:"listen"`
			Port         uint16   `yaml:"port"`
			Token        string   `yaml:"token"`
			Debug        bool     `yaml:"debug"`
			AllowedHosts []string `yaml:"allowed_hosts"`
		} `yaml:"dashboard"`
		Rules   []*Rule `yaml:"rules"`
		CodeDir string  `yaml:"codedir"`
	}
	cfg.ID = "unset"
	cfg.Server = "127.0.0.1:6154"
	cfg.SSL.Enabled = false
	cfg.SSL.Insecure = false
	cfg.Dashboard.Enabled = true
	cfg.Dashboard.Listen = "127.0.0.1"
	cfg.Dashboard.Port = 8080
	cfg.Secret = "0123456789"
	cfg.Link.ReadTimeout = time.Second
	cfg.Link.WriteTimeout = time.Second
	cfg.Log.Dir = "./logs"
	cfg.Log.Size = 50 * 1024 * 1024
	cfg.Log.Rotate = 7
	cfg.CodeDir = "./code"
	runtime.Assert(yaml.Decode(dir, &cfg))
	mode := SSLMode(cfg.SSL.Mode)
	if mode == "" {
		if cfg.SSL.Enabled {
			mode = SSLTLS
		} else {
			mode = SSLPlain
		}
	}
	switch mode {
	case SSLAuto, SSLTLS, SSLPlain:
	default:
		panic(fmt.Sprintf("unsupported ssl.mode: %q", cfg.SSL.Mode))
	}
	if len(cfg.Secret) < 16 || cfg.Secret == "0123456789" {
		panic("secret must be at least 16 bytes and must not use the default placeholder")
	}
	if cfg.Dashboard.Listen == "" {
		cfg.Dashboard.Listen = "127.0.0.1"
	}
	if cfg.Dashboard.Token == "" {
		cfg.Dashboard.Token = cfg.DashboardToken
	}
	for i, t := range cfg.Rules {
		if t == nil {
			panic("rule must not be null")
		}
		switch t.Type {
		case "shell", "vnc", "bench", "code-server":
		default:
			panic(fmt.Sprintf("unsupported type: %s", t.Type))
		}
		if t.LocalAddr == "" {
			t.LocalAddr = "127.0.0.1"
		}
		t.Configured = true
		if t.Token == "" {
			t.Token = cfg.Dashboard.Token
		}
		if len(t.AllowedHosts) == 0 {
			t.AllowedHosts = append([]string(nil), cfg.Dashboard.AllowedHosts...)
		}
		cfg.Rules[i] = t
	}
	if cfg.Link.ReadTimeout <= 0 {
		cfg.Link.ReadTimeout = 5 * time.Second
	}
	if cfg.Link.WriteTimeout <= 0 {
		cfg.Link.WriteTimeout = 5 * time.Second
	}
	if !filepath.IsAbs(cfg.Log.Dir) {
		dir, err := os.Executable()
		runtime.Assert(err)
		cfg.Log.Dir = filepath.Join(filepath.Dir(dir), cfg.Log.Dir)
	}
	if !filepath.IsAbs(cfg.CodeDir) {
		dir, err := os.Executable()
		runtime.Assert(err)
		cfg.CodeDir = filepath.Join(filepath.Dir(dir), cfg.CodeDir)
	}
	return &Configure{
		ID:                    cfg.ID,
		Server:                cfg.Server,
		UseSSL:                cfg.SSL.Enabled,
		SSLMode:               mode,
		SSLInsecure:           cfg.SSL.Insecure,
		Hasher:                hash.New(cfg.Secret, 60),
		ReadTimeout:           cfg.Link.ReadTimeout,
		WriteTimeout:          cfg.Link.WriteTimeout,
		LogDir:                cfg.Log.Dir,
		LogSize:               cfg.Log.Size,
		LogRotate:             cfg.Log.Rotate,
		DashboardEnabled:      cfg.Dashboard.Enabled,
		DashboardListen:       cfg.Dashboard.Listen,
		DashboardPort:         cfg.Dashboard.Port,
		DashboardToken:        cfg.Dashboard.Token,
		DashboardDebug:        cfg.Dashboard.Debug,
		DashboardAllowedHosts: cfg.Dashboard.AllowedHosts,
		Rules:                 cfg.Rules,
		CodeDir:               cfg.CodeDir,
	}
}

// ValidateWebSecurity rejects unauthenticated listeners that are reachable
// beyond loopback. It is called before any listener starts.
func (cfg *Configure) ValidateWebSecurity() error {
	if cfg == nil {
		return nil
	}
	if cfg.DashboardEnabled && cfg.DashboardToken == "" && !webListenerIsLoopback(cfg.DashboardListen) {
		return fmt.Errorf("dashboard token is required for non-loopback listen address %q", cfg.DashboardListen)
	}
	for _, rule := range cfg.Rules {
		if rule != nil && rule.Token == "" && !webListenerIsLoopback(rule.LocalAddr) {
			return fmt.Errorf("rule %q token is required for non-loopback listen address %q", rule.Name, rule.LocalAddr)
		}
	}
	return nil
}

func webListenerIsLoopback(addr string) bool {
	if addr == "" || strings.EqualFold(addr, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(addr, "[]"))
	return ip != nil && ip.IsLoopback()
}

// DashboardURL returns the desktop-friendly dashboard URL. An unspecified
// listen address is opened through loopback rather than advertised as a
// remotely reachable address.
func (cfg *Configure) DashboardURL() string {
	if cfg == nil || !cfg.DashboardEnabled {
		return ""
	}
	host := cfg.DashboardListen
	if host == "" {
		host = "127.0.0.1"
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	u := url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort(host, strconv.Itoa(int(cfg.DashboardPort))),
		Path:   "/",
	}
	if cfg.DashboardToken != "" {
		u.RawQuery = url.Values{"token": {cfg.DashboardToken}}.Encode()
	}
	return u.String()
}
