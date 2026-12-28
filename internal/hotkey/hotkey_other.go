//go:build !windows

package hotkey

type stubListener struct{}

// NewWindows returns an unsupported controller on non-Windows platforms.
func NewWindows() Controller { return stubListener{} }

func (stubListener) Supported() bool    { return false }
func (stubListener) Combo() string      { return DefaultCombo }
func (stubListener) Start(func()) error { return ErrUnsupported }
func (stubListener) Stop() error        { return nil }
