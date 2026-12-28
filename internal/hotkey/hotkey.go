// Package hotkey manages an opt-in global copy-next keyboard shortcut.
package hotkey

import "errors"

// DefaultCombo is the human-readable shortcut registered by the desktop app.
const DefaultCombo = "Ctrl+Shift+Space"

// ErrUnsupported is returned on platforms without global hotkey support.
var ErrUnsupported = errors.New("global hotkey is only supported on Windows")

// Controller registers and tears down the global shortcut listener.
type Controller interface {
	Supported() bool
	Combo() string
	Start(onTrigger func()) error
	Stop() error
}
