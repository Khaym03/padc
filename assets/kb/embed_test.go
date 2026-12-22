package kbassets

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestActionKBJSON(t *testing.T) {
	data, err := ActionKBJSON()
	if err != nil {
		t.Fatalf("ActionKBJSON() error = %v", err)
	}
	if !utf8.Valid(data) {
		t.Fatal("ActionKBJSON() is not valid UTF-8")
	}
	if !json.Valid(data) {
		t.Fatal("ActionKBJSON() is not valid JSON")
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("ActionKBJSON() unmarshal error = %v", err)
	}
	if len(root) == 0 {
		t.Fatal("ActionKBJSON() decoded to empty object")
	}
}

func TestTypeRefJSON(t *testing.T) {
	data, err := TypeRefJSON()
	if err != nil {
		t.Fatalf("TypeRefJSON() error = %v", err)
	}
	if !utf8.Valid(data) {
		t.Fatal("TypeRefJSON() is not valid UTF-8")
	}
	if !json.Valid(data) {
		t.Fatal("TypeRefJSON() is not valid JSON")
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("TypeRefJSON() unmarshal error = %v", err)
	}
	if len(root) == 0 {
		t.Fatal("TypeRefJSON() decoded to empty object")
	}
}

func TestPromptAndLicense(t *testing.T) {
	prompt, err := PromptClassic()
	if err != nil {
		t.Fatalf("PromptClassic() error = %v", err)
	}
	if strings.TrimSpace(prompt) == "" {
		t.Fatal("PromptClassic() is empty")
	}

	license, err := License()
	if err != nil {
		t.Fatalf("License() error = %v", err)
	}
	if !strings.Contains(license, "Creative Commons") && !strings.Contains(license, "CC BY 4.0") {
		t.Fatalf("License() missing expected CC BY 4.0 attribution: %q", license)
	}
}

func TestProbeCorpusFixture(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "probe-corpus.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", path, err)
	}
	if !utf8.Valid(data) {
		t.Fatal("probe-corpus.json is not valid UTF-8")
	}
	if !json.Valid(data) {
		t.Fatal("probe-corpus.json is not valid JSON")
	}
}
