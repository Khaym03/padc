package hotkey

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestDefaultComboAndStopWhenIdle(t *testing.T) {
	if DefaultCombo != "Ctrl+Shift+Space" {
		t.Fatalf("DefaultCombo = %q", DefaultCombo)
	}
	c := NewWindows()
	if c.Combo() != DefaultCombo {
		t.Fatalf("Combo() = %q", c.Combo())
	}
	if err := c.Stop(); err != nil {
		t.Fatalf("Stop() when idle returned error: %v", err)
	}
}

func TestWinMsgSizeOnWindows64(t *testing.T) {
	if runtime.GOOS != "windows" || unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("windows amd64/arm64 layout test")
	}
	var m winMsg
	if got := unsafe.Sizeof(m); got != 48 {
		t.Fatalf("sizeof(winMsg) = %d, want 48", got)
	}
}
