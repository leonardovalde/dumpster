package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config represents the top-level dumpster configuration file (~/.config/dumpster/config.yaml).
type Config struct {
	Contexts  []ContextConfig `yaml:"contexts"`
	OutputDir string          `yaml:"output_dir"`
}

// ContextConfig describes a named database connection context (kubeconfig-style).
type ContextConfig struct {
	Name        string `yaml:"name"`
	Engine      string `yaml:"engine"`
	Host        string `yaml:"host"`
	Port        int    `yaml:"port"`
	User        string `yaml:"user"`
	PasswordEnv string `yaml:"password_env,omitempty"`
	Database    string `yaml:"database,omitempty"`
	SSLMode     string `yaml:"sslmode,omitempty"`
}

// DefaultConfigPath returns the standard location for dumpster's configuration file.
func DefaultConfigPath() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "dumpster", "config.yaml")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".config", "dumpster", "config.yaml")
	}
	return filepath.Join(home, ".config", "dumpster", "config.yaml")
}

// DefaultOutputDir returns the default directory where dumps are saved.
func DefaultOutputDir() string {
	return "~/dumps"
}

// SampleConfig returns an example configuration matching the README.
func SampleConfig() *Config {
	return &Config{
		Contexts: []ContextConfig{
			{
				Name:        "prod-mysql",
				Engine:      "mysql",
				Host:        "db.example.internal",
				Port:        3306,
				User:        "backup",
				PasswordEnv: "PROD_MYSQL_PASS",
			},
			{
				Name:        "local-pg",
				Engine:      "postgres",
				Host:        "localhost",
				Port:        5432,
				User:        "postgres",
				PasswordEnv: "PGPASSWORD",
			},
		},
		OutputDir: DefaultOutputDir(),
	}
}

// Load reads, normalizes, and validates a YAML configuration file.
func Load(path string) (*Config, error) {
	expanded := ExpandPath(path)
	data, err := os.ReadFile(expanded)
	if err != nil {
		return nil, err
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", expanded, err)
	}

	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config %s: %w", expanded, err)
	}

	return &cfg, nil
}

// Save writes the configuration to disk with restrictive permissions.
func Save(path string, cfg *Config) error {
	if cfg == nil {
		return errors.New("config is nil")
	}
	expanded := ExpandPath(path)
	if err := os.MkdirAll(filepath.Dir(expanded), 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	header := "# dumpster configuration - never store plaintext passwords; use password_env\n"
	if err := os.WriteFile(expanded, append([]byte(header), data...), 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// applyDefaults populates omitted optional fields.
func (c *Config) applyDefaults() {
	if strings.TrimSpace(c.OutputDir) == "" {
		c.OutputDir = DefaultOutputDir()
	}
	for i := range c.Contexts {
		ctx := &c.Contexts[i]
		ctx.Engine = strings.ToLower(strings.TrimSpace(ctx.Engine))
		if ctx.Engine == "postgresql" || ctx.Engine == "pg" {
			ctx.Engine = "postgres"
		}
		if ctx.Engine == "mariadb" {
			ctx.Engine = "mysql"
		}
		if ctx.Host == "" {
			ctx.Host = "localhost"
		}
		if ctx.Port == 0 {
			switch ctx.Engine {
			case "mysql":
				ctx.Port = 3306
			case "postgres":
				ctx.Port = 5432
			}
		}
	}
}

// Validate checks that the configuration is well-formed.
func (c *Config) Validate() error {
	seen := make(map[string]struct{}, len(c.Contexts))
	for i, ctx := range c.Contexts {
		if strings.TrimSpace(ctx.Name) == "" {
			return fmt.Errorf("contexts[%d]: name is required", i)
		}
		if _, exists := seen[ctx.Name]; exists {
			return fmt.Errorf("duplicate context name %q", ctx.Name)
		}
		seen[ctx.Name] = struct{}{}

		if strings.TrimSpace(ctx.Engine) == "" {
			return fmt.Errorf("context %q: engine is required", ctx.Name)
		}
		if strings.TrimSpace(ctx.User) == "" {
			return fmt.Errorf("context %q: user is required", ctx.Name)
		}
		if ctx.Port < 0 || ctx.Port > 65535 {
			return fmt.Errorf("context %q: invalid port %d", ctx.Name, ctx.Port)
		}
	}
	return nil
}

// FindContext returns the context matching name.
func (c *Config) FindContext(name string) (*ContextConfig, error) {
	for i := range c.Contexts {
		if c.Contexts[i].Name == name {
			return &c.Contexts[i], nil
		}
	}
	return nil, fmt.Errorf("context %q not found", name)
}

// ResolvedOutputDir returns OutputDir with leading ~ expanded.
func (c *Config) ResolvedOutputDir() string {
	dir := c.OutputDir
	if strings.TrimSpace(dir) == "" {
		dir = DefaultOutputDir()
	}
	return ExpandPath(dir)
}

// ResolvePassword looks up the context's password from its configured environment variable.
func (c ContextConfig) ResolvePassword() (string, bool) {
	if strings.TrimSpace(c.PasswordEnv) == "" {
		return "", false
	}
	return os.LookupEnv(c.PasswordEnv)
}

// ExpandPath expands a leading "~/" or "~" to the user's home directory.
func ExpandPath(p string) string {
	if p == "" {
		return p
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return p
		}
		if p == "~" {
			return home
		}
		return filepath.Join(home, p[2:])
	}
	return p
}
