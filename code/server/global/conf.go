package global

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/lwch/runtime"
	"github.com/lwch/yaml"
	"org.mutantcat.chickreomte/code/hash"
	"org.mutantcat.chickreomte/code/utils"
)

// Configure server configure
type Configure struct {
	Listen         uint16
	Hasher         *hash.Hasher
	ClientSecrets  map[string]string
	AllowedTargets map[string][]string
	TLSKey         string
	TLSCrt         string
	TLSEnabled     *bool
	ReadTimeout    time.Duration
	WriteTimeout   time.Duration
	LogDir         string
	LogSize        utils.Bytes
	LogRotate      int
}

// LoadConf load configure file
func LoadConf(dir string) *Configure {
	cfg, err := LoadConfWithError(dir)
	runtime.Assert(err)
	return cfg
}

// LoadConfWithError loads and validates the server configuration.
func LoadConfWithError(dir string) (*Configure, error) {
	var cfg struct {
		Listen         uint16              `yaml:"listen"`
		Secret         string              `yaml:"secret"`
		ClientSecrets  map[string]string   `yaml:"client_secrets"`
		AllowedTargets map[string][]string `yaml:"allowed_targets"`
		Link           struct {
			ReadTimeout  time.Duration `yaml:"read_timeout"`
			WriteTimeout time.Duration `yaml:"write_timeout"`
		} `yaml:"link"`
		Log struct {
			Dir    string      `yaml:"dir"`
			Size   utils.Bytes `yaml:"size"`
			Rotate int         `yaml:"rotate"`
		} `yaml:"log"`
		TLS struct {
			Enabled *bool  `yaml:"enabled"`
			Key     string `yaml:"key"`
			Crt     string `yaml:"crt"`
		} `yaml:"tls"`
	}
	cfg.Listen = 6154
	cfg.Secret = ""
	cfg.Link.ReadTimeout = time.Second
	cfg.Link.WriteTimeout = time.Second
	cfg.Log.Dir = "./logs"
	cfg.Log.Size = 50 * 1024 * 1024
	cfg.Log.Rotate = 7
	if err := yaml.Decode(dir, &cfg); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(cfg.Log.Dir) {
		executable, err := os.Executable()
		if err != nil {
			return nil, err
		}
		cfg.Log.Dir = filepath.Join(filepath.Dir(executable), cfg.Log.Dir)
	}
	var tlsEnabled *bool
	if cfg.TLS.Enabled != nil {
		value := *cfg.TLS.Enabled
		tlsEnabled = &value
	}
	if len(cfg.ClientSecrets) == 0 {
		if cfg.Secret == "" {
			return nil, errors.New("secret or client_secrets is required")
		}
		if cfg.Secret == "0123456789" || len(cfg.Secret) < 16 {
			return nil, errors.New("secret must be at least 16 bytes and must not use the example default")
		}
	}
	for id, secret := range cfg.ClientSecrets {
		if id == "" || len(secret) < 16 {
			return nil, errors.New("client_secrets requires non-empty client ids and secrets of at least 16 bytes")
		}
	}
	configured := &Configure{
		Listen:         cfg.Listen,
		Hasher:         hash.New(cfg.Secret, 60),
		ClientSecrets:  cfg.ClientSecrets,
		AllowedTargets: cfg.AllowedTargets,
		TLSKey:         cfg.TLS.Key,
		TLSCrt:         cfg.TLS.Crt,
		TLSEnabled:     tlsEnabled,
		ReadTimeout:    cfg.Link.ReadTimeout,
		WriteTimeout:   cfg.Link.WriteTimeout,
		LogDir:         cfg.Log.Dir,
		LogSize:        cfg.Log.Size,
		LogRotate:      cfg.Log.Rotate,
	}
	if _, err := configured.TLSMode(); err != nil {
		return nil, err
	}
	return configured, nil
}

// TLSMode resolves the legacy key/crt configuration and the optional explicit
// tls.enabled switch. A partial key/crt pair is always invalid.
func (c *Configure) TLSMode() (bool, error) {
	hasKey := len(c.TLSKey) > 0
	hasCrt := len(c.TLSCrt) > 0
	if hasKey != hasCrt {
		return false, errors.New("tls.key and tls.crt must be configured together")
	}
	if c.TLSEnabled != nil {
		if *c.TLSEnabled && !hasKey {
			return false, errors.New("tls.enabled requires both tls.key and tls.crt")
		}
		return *c.TLSEnabled, nil
	}
	return hasKey && hasCrt, nil
}
