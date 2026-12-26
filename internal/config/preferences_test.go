package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPreferencesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "preferences.toml")
	if p, err := LoadPreferences(path); err != nil || p != DefaultPreferences() {
		t.Fatalf("missing file = %+v, %v", p, err)
	}

	want := Preferences{Language: "en", Theme: "dark", SubflowScope: ScopeLocal, Onboarded: true}
	if err := SavePreferences(path, want); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadPreferences(path); err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}

	want.Theme = "neon"
	if err := SavePreferences(path, want); err == nil {
		t.Error("an invalid theme was saved")
	}
}

func TestPreferencesIgnoreUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.toml")
	if err := os.WriteFile(path, []byte("language = \"en\"\nfrom_the_future = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, err := LoadPreferences(path); err != nil || p.Language != "en" || p.SubflowScope != ScopeGlobal {
		t.Fatalf("got %+v, %v", p, err)
	}
}
