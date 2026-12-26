//go:build server

package main

import (
	"os"
	"path/filepath"

	"github.com/Khaym03/padc/internal/desktop"
)

// fileClipboard stands in for the Windows clipboard so the app can be tried in a browser:
//
//	go run -tags server ./cmd/padc-desktop   # then open http://localhost:8080
type fileClipboard struct{ path string }

func (c fileClipboard) ReadText() (string, error) {
	raw, err := os.ReadFile(c.path)
	return string(raw), err
}

func (c fileClipboard) WriteText(text string) error {
	return os.WriteFile(c.path, []byte(text), 0o600)
}

func configurePlatform(o *desktop.Options) {
	o.Service.Clipboard = fileClipboard{filepath.Join(os.TempDir(), "padc-clipboard.txt")}
}
