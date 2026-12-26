//go:build !windows

package clisetup

import "errors"

var errWindowsOnly = errors.New("the CLI is only added to PATH on Windows")

// AddToPath is only supported on Windows.
func AddToPath(string) error { return errWindowsOnly }

// RemoveFromPath is only supported on Windows.
func RemoveFromPath(string) error { return errWindowsOnly }
