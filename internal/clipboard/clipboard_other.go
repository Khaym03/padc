//go:build !windows

package clipboard

import "fmt"

// WriteText is only natively supported on Windows.
func WriteText(_ string) error {
	return fmt.Errorf("native clipboard write is only supported on Windows; use --stdout")
}

// ReadText is only natively supported on Windows.
func ReadText() (string, error) {
	return "", fmt.Errorf("native clipboard read is only supported on Windows; use --stdin")
}
