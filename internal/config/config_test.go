package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMissingReturnsDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does-not-exist.toml")
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}
	want := Default()
	if got != want {
		t.Fatalf("Load() = %+v, want %+v", got, want)
	}
}

func TestLoadPartialMergesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	content := "theme = \"tokyo-night\"\n\n[kb]\nauto_check_updates = true\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile error = %v", err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.Theme != "tokyo-night" {
		t.Fatalf("Theme = %q, want tokyo-night", got.Theme)
	}
	if got.Density != DefaultDensity {
		t.Fatalf("Density = %q, want %q", got.Density, DefaultDensity)
	}
	if got.WatchIntervalMS != DefaultWatchIntervalMS {
		t.Fatalf("WatchIntervalMS = %d, want %d", got.WatchIntervalMS, DefaultWatchIntervalMS)
	}
	if !got.KB.AutoCheckUpdates {
		t.Fatal("KB.AutoCheckUpdates = false, want true")
	}
}

func TestLoadUnknownKeyFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("typo_key = true\n"), 0o644); err != nil {
		t.Fatalf("WriteFile error = %v", err)
	}
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() error = nil, want unknown key error")
	}
	if !strings.Contains(err.Error(), "typo_key") {
		t.Fatalf("error = %q, want key name typo_key", err.Error())
	}
}

func TestLoadInvalidTOMLFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("theme = [unclosed\n"), 0o644); err != nil {
		t.Fatalf("WriteFile error = %v", err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Load() error = nil, want parse error")
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{name: "invalid theme", mutate: func(c *Config) { c.Theme = "solarized" }},
		{name: "invalid density", mutate: func(c *Config) { c.Density = "ultra" }},
		{name: "watch interval too small", mutate: func(c *Config) { c.WatchIntervalMS = 10 }},
		{name: "empty flows dir", mutate: func(c *Config) { c.FlowsDir = "   " }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Default()
			tc.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("Validate() error = nil, want error for %s", tc.name)
			}
		})
	}

	if err := Default().Validate(); err != nil {
		t.Fatalf("Default().Validate() error = %v", err)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", ".padc")
	path := filepath.Join(dir, "config.toml")

	want := Config{
		Theme:           "catppuccin-mocha",
		Density:         "compact",
		FlowsDir:        `C:\flows`,
		WatchIntervalMS: 150,
		StrictCheck:     true,
		KB: KBConfig{
			AutoCheckUpdates: true,
			CacheDir:         `C:\cache\kb`,
		},
	}

	if err := Save(path, want); err != nil {
		t.Fatalf("Save() initial error = %v", err)
	}

	// Overwrite existing file cleanly (important on Windows atomic rename).
	want.Theme = "gruvbox"
	want.WatchIntervalMS = 300
	if err := Save(path, want); err != nil {
		t.Fatalf("Save() overwrite error = %v", err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got != want {
		t.Fatalf("round-trip mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir error = %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.toml" {
		t.Fatalf("unexpected files left in %s: %v", dir, entries)
	}
}

func TestSaveInvalidConfigFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := Default()
	cfg.Theme = "nope"
	if err := Save(path, cfg); err == nil {
		t.Fatal("Save() error = nil, want validation error")
	}
}

func TestDefaultPathHonorsEnvOverride(t *testing.T) {
	custom := filepath.Join(t.TempDir(), "custom.toml")
	t.Setenv("PADC_CONFIG", custom)

	got, err := DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath() error = %v", err)
	}
	if got != custom {
		t.Fatalf("DefaultPath() = %q, want %q", got, custom)
	}
}

func TestDefaultFlowsDirUsesPadcHome(t *testing.T) {
	got := Default().FlowsDir
	want := DefaultFlowsDirPath()
	if got != want {
		t.Fatalf("Default().FlowsDir = %q, want %q", got, want)
	}
	suffix := filepath.Join(".padc", "flows")
	if !strings.HasSuffix(got, suffix) {
		t.Fatalf("Default().FlowsDir = %q, want suffix %q", got, suffix)
	}
}
