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

// Subflow scopes in PAD. Global subflows share every variable of the flow; local ones need their
// input and output parameters created by hand in PAD, which is where most mistakes happen.
const (
	ScopeGlobal = "global"
	ScopeLocal  = "local"
)

// Preferences holds the choices made in the desktop app. They live in their own file because
// config.toml rejects unknown keys, so adding them there would break padc versions already installed.
type Preferences struct {
	Language     string `toml:"language" json:"language"`           // "es" or "en".
	Theme        string `toml:"theme" json:"theme"`                 // "system", "light" or "dark".
	SubflowScope string `toml:"subflow_scope" json:"subflow_scope"` // Scope suggested for new subflows.
	Onboarded    bool   `toml:"onboarded" json:"onboarded"`         // The first-run wizard was completed.

	// UpdateAttempt is the version whose installation was last started. Still running an older
	// version afterwards means it failed, so the app stops offering the same restart in a loop.
	UpdateAttempt string `toml:"update_attempt,omitempty" json:"-"`
}

// DefaultPreferences returns the preferences used before the wizard is completed.
func DefaultPreferences() Preferences {
	return Preferences{Language: "es", Theme: "system", SubflowScope: ScopeGlobal}
}

// PreferencesPath returns preferences.toml next to config.toml.
func PreferencesPath() (string, error) {
	cfg, err := DefaultPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(cfg), "preferences.toml"), nil
}

// Validate verifies that every preference contains a supported value.
func (p Preferences) Validate() error {
	for _, f := range []struct {
		name, value string
		valid       []string
	}{
		{"language", p.Language, []string{"es", "en"}},
		{"theme", p.Theme, []string{"system", "light", "dark"}},
		{"subflow_scope", p.SubflowScope, []string{ScopeGlobal, ScopeLocal}},
	} {
		if !slices.Contains(f.valid, f.value) {
			return fmt.Errorf("invalid %s %q (valid: %s)", f.name, f.value, strings.Join(f.valid, ", "))
		}
	}
	return nil
}

// LoadPreferences reads path over the defaults. A missing file returns the defaults, and unknown
// keys are ignored so an older padc can read a file written by a newer one.
func LoadPreferences(path string) (Preferences, error) {
	p := DefaultPreferences()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, fmt.Errorf("read preferences %q: %w", path, err)
	}
	if err := toml.Unmarshal(data, &p); err != nil {
		return DefaultPreferences(), fmt.Errorf("parse preferences %q: %w", path, err)
	}
	if err := p.Validate(); err != nil {
		return DefaultPreferences(), fmt.Errorf("validate preferences %q: %w", path, err)
	}
	return p, nil
}

// SavePreferences validates p and writes it atomically.
func SavePreferences(path string, p Preferences) error {
	if err := p.Validate(); err != nil {
		return err
	}
	return writeTOMLAtomic(path, p)
}
