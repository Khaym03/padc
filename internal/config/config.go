// Package config loads, validates, and atomically persists padc user configuration.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Default and validation constants.
const (
	DefaultTheme           = "muted-slate"
	DefaultDensity         = "normal"
	DefaultFlowsDir        = "./flows"
	DefaultWatchIntervalMS = 250
	MinWatchIntervalMS     = 50
)

// ValidThemes lists the supported TUI color themes.
var ValidThemes = []string{
	"muted-slate",
	"catppuccin-mocha",
	"tokyo-night",
	"gruvbox",
	"terminal",
}

// ValidDensities lists the supported TUI layout densities.
var ValidDensities = []string{
	"compact",
	"normal",
	"comfortable",
}

// Config represents the user configuration persisted in config.toml.
type Config struct {
	Theme           string   `toml:"theme" json:"theme"`
	Density         string   `toml:"density" json:"density"`
	FlowsDir        string   `toml:"flows_dir" json:"flows_dir"`
	WatchIntervalMS int      `toml:"watch_interval_ms" json:"watch_interval_ms"`
	StrictCheck     bool     `toml:"strict_check" json:"strict_check"`
	KB              KBConfig `toml:"kb" json:"kb"`
}

// KBConfig holds Action Knowledge Base caching and update settings.
type KBConfig struct {
	AutoCheckUpdates bool   `toml:"auto_check_updates" json:"auto_check_updates"`
	CacheDir         string `toml:"cache_dir" json:"cache_dir"`
}

// DefaultFlowsDirPath returns the default per-user flows directory (%USERPROFILE%\.padc\flows),
// falling back to DefaultFlowsDir if the user home directory cannot be resolved.
func DefaultFlowsDirPath() string {
	dir, err := DefaultDir()
	if err != nil {
		return DefaultFlowsDir
	}
	return filepath.Join(dir, "flows")
}

// Default returns the canonical default configuration.
func Default() Config {
	return Config{
		Theme:           DefaultTheme,
		Density:         DefaultDensity,
		FlowsDir:        DefaultFlowsDirPath(),
		WatchIntervalMS: DefaultWatchIntervalMS,
		StrictCheck:     false,
		KB: KBConfig{
			AutoCheckUpdates: false,
		},
	}
}

// DefaultDir returns the default per-user padc directory (%USERPROFILE%\.padc).
func DefaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home directory: %w", err)
	}
	return filepath.Join(home, ".padc"), nil
}

// DefaultPath returns the configuration file path, honoring PADC_CONFIG when set.
func DefaultPath() (string, error) {
	if override := strings.TrimSpace(os.Getenv("PADC_CONFIG")); override != "" {
		return override, nil
	}
	dir, err := DefaultDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

// Validate verifies that all configuration fields contain supported values.
func (c Config) Validate() error {
	if !slices.Contains(ValidThemes, c.Theme) {
		return fmt.Errorf("invalid theme %q (valid: %s)", c.Theme, strings.Join(ValidThemes, ", "))
	}
	if !slices.Contains(ValidDensities, c.Density) {
		return fmt.Errorf("invalid density %q (valid: %s)", c.Density, strings.Join(ValidDensities, ", "))
	}
	if c.WatchIntervalMS < MinWatchIntervalMS {
		return fmt.Errorf("watch_interval_ms must be >= %d, got %d", MinWatchIntervalMS, c.WatchIntervalMS)
	}
	if strings.TrimSpace(c.FlowsDir) == "" {
		return errors.New("flows_dir must not be empty")
	}
	return nil
}

// Load reads and validates config.toml at path, merging onto Default().
// A missing file is not an error and returns Default().
func Load(path string) (Config, error) {
	cfg := Default()

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return Config{}, fmt.Errorf("read config %q: %w", path, err)
	}

	md, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return Config{}, fmt.Errorf("parse config %q: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, k := range undecoded {
			keys[i] = k.String()
		}
		return Config{}, fmt.Errorf("unknown config keys in %q: %s", path, strings.Join(keys, ", "))
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("validate config %q: %w", path, err)
	}
	return cfg, nil
}

// Save validates cfg and writes it atomically to path using write-temp -> rename.
func Save(path string, cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("validate config: %w", err)
	}
	return writeTOMLAtomic(path, cfg)
}

func writeTOMLAtomic(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create config directory %q: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := toml.NewEncoder(tmp).Encode(v); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("encode config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp config file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp config file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace config %q: %w", path, err)
	}
	cleanup = false
	return nil
}
