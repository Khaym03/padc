package workspace

import (
	"os"
	"path/filepath"
	"strings"
)

// DefaultUserConfigDir returns the per-user global padc config directory (%USERPROFILE%\.padc),
// honoring PADC_HOME when set.
func DefaultUserConfigDir() string {
	if override := strings.TrimSpace(os.Getenv("PADC_HOME")); override != "" {
		return override
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".padc")
}

// DefaultGlobalNamesPath returns <userConfigDir>\names.json.
func DefaultGlobalNamesPath() string {
	dir := DefaultUserConfigDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "names.json")
}

// DefaultGlobalConnectionsPath returns <userConfigDir>\connections.json.
func DefaultGlobalConnectionsPath() string {
	dir := DefaultUserConfigDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "connections.json")
}

// DefaultTestResultsDir returns <userConfigDir>\test-results.
func DefaultTestResultsDir() string {
	dir := DefaultUserConfigDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "test-results")
}
