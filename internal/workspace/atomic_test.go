package workspace

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileAtomicCreatesAndOverwrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "sub")
	path := filepath.Join(dir, "state.json")

	first := []byte("{\"v\":1}\n")
	if err := WriteFileAtomic(path, first, 0o644); err != nil {
		t.Fatalf("initial WriteFileAtomic() error = %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if !bytes.Equal(got, first) {
		t.Fatalf("content = %q, want %q", got, first)
	}

	second := []byte("{\"v\":2,\"ok\":true}\n")
	if err := WriteFileAtomic(path, second, 0o644); err != nil {
		t.Fatalf("overwrite WriteFileAtomic() error = %v", err)
	}
	got, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() after overwrite error = %v", err)
	}
	if !bytes.Equal(got, second) {
		t.Fatalf("content after overwrite = %q, want %q", got, second)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "state.json" {
		t.Fatalf("leftover temp files in %s: %v", dir, entries)
	}
}
