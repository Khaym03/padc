// Package kbassets embeds the offline Classic Robin Action Knowledge Base assets
// sourced from JoeG592/pad-robin-action-kb (CC BY 4.0, Joe Green).
package kbassets

import (
	"bytes"
	"compress/gzip"
	"embed"
	"fmt"
	"io"
)

// FS exposes the raw embedded Knowledge Base asset files.
//
//go:embed action_kb.json.gz type_ref.json.gz prompt_classic.md LICENSE-CC-BY-4.0.txt
var FS embed.FS

// ActionKBJSON decompresses and returns the embedded PAD_Robin_ActionKB.json payload.
func ActionKBJSON() ([]byte, error) {
	return readGzipFile("action_kb.json.gz")
}

// TypeRefJSON decompresses and returns the embedded PAD_Robin_TypeReference.json payload.
func TypeRefJSON() ([]byte, error) {
	return readGzipFile("type_ref.json.gz")
}

// PromptClassic returns the embedded Classic Robin template-filler prompt.
func PromptClassic() (string, error) {
	data, err := FS.ReadFile("prompt_classic.md")
	if err != nil {
		return "", fmt.Errorf("read embedded prompt_classic.md: %w", err)
	}
	return string(data), nil
}

// License returns the embedded CC BY 4.0 attribution license text.
func License() (string, error) {
	data, err := FS.ReadFile("LICENSE-CC-BY-4.0.txt")
	if err != nil {
		return "", fmt.Errorf("read embedded LICENSE-CC-BY-4.0.txt: %w", err)
	}
	return string(data), nil
}

func readGzipFile(name string) ([]byte, error) {
	raw, err := FS.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("read embedded %s: %w", name, err)
	}
	gr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("open gzip stream for %s: %w", name, err)
	}
	defer func() { _ = gr.Close() }()

	out, err := io.ReadAll(gr)
	if err != nil {
		return nil, fmt.Errorf("decompress %s: %w", name, err)
	}
	return out, nil
}
