// Package clisetup keeps the padc CLI installed next to the desktop app. The app carries the CLI
// inside its own executable, so updating the app updates both and they never drift apart.
package clisetup

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ExeName is the CLI's file name, the one AI agents run.
const ExeName = "padc.exe"

// Write puts the CLI into dir unless that exact version is already there. A CLI that is running
// cannot be overwritten on Windows but can be renamed, so it is moved aside and deleted next time.
func Write(dir string, cli []byte) error {
	if len(cli) == 0 {
		return errors.New("this build does not include the CLI")
	}
	target := filepath.Join(dir, ExeName)
	old, _ := filepath.Glob(target + ".old.*")
	for _, f := range old {
		_ = os.Remove(f)
	}
	if cur, err := os.ReadFile(target); err == nil && bytes.Equal(cur, cli) {
		return nil
	}

	tmp := target + ".new"
	if err := os.WriteFile(tmp, cli, 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err == nil {
		return nil
	}
	aside := fmt.Sprintf("%s.old.%d", target, time.Now().UnixNano())
	if err := os.Rename(target, aside); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Rename(aside, target)
		return err
	}
	_ = os.Remove(aside)
	return nil
}

// Status describes which CLI the user's terminal and AI agents run.
type Status struct {
	Installed bool   `json:"installed"`
	Path      string `json:"path"`
	OtherPath string `json:"otherPath,omitempty"` // Another padc that takes priority in PATH, such as the MSI's.
}

// Inspect reports the CLI in dir and whether another one hides it.
func Inspect(dir string) Status {
	s := Status{Path: filepath.Join(dir, ExeName)}
	if _, err := os.Stat(s.Path); err == nil {
		s.Installed = true
	}
	if found, err := exec.LookPath("padc"); err == nil && !strings.EqualFold(filepath.Clean(found), s.Path) {
		s.OtherPath = found
	}
	return s
}

// addEntry appends dir to a PATH value, reporting whether it had to.
func addEntry(path, dir string) (string, bool) {
	for e := range strings.SplitSeq(path, ";") {
		if sameDir(e, dir) {
			return path, false
		}
	}
	if path == "" {
		return dir, true
	}
	return strings.TrimRight(path, ";") + ";" + dir, true
}

// removeEntry drops dir from a PATH value, leaving every other entry as it was.
func removeEntry(path, dir string) (string, bool) {
	var kept []string
	removed := false
	for e := range strings.SplitSeq(path, ";") {
		if e != "" && sameDir(e, dir) {
			removed = true
			continue
		}
		kept = append(kept, e)
	}
	if !removed {
		return path, false
	}
	return strings.Join(kept, ";"), true
}

func sameDir(a, b string) bool {
	norm := func(s string) string { return strings.TrimRight(strings.Trim(strings.TrimSpace(s), `"`), `\/`) }
	return strings.EqualFold(norm(a), norm(b))
}
