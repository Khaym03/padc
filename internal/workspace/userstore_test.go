package workspace

import (
	"path/filepath"
	"testing"
)

func TestUserStoreHonorsPADCHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "custom-padc")
	t.Setenv("PADC_HOME", home)

	if got := DefaultUserConfigDir(); got != home {
		t.Fatalf("DefaultUserConfigDir() = %q, want %q", got, home)
	}
	if got := DefaultGlobalNamesPath(); got != filepath.Join(home, "names.json") {
		t.Fatalf("DefaultGlobalNamesPath() = %q", got)
	}
	if got := DefaultGlobalConnectionsPath(); got != filepath.Join(home, "connections.json") {
		t.Fatalf("DefaultGlobalConnectionsPath() = %q", got)
	}
}
