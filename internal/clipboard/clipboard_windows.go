//go:build windows

package clipboard

import (
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

var (
	user32             = syscall.NewLazyDLL("user32.dll")
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	procOpenClipboard  = user32.NewProc("OpenClipboard")
	procCloseClipboard = user32.NewProc("CloseClipboard")
	procEmptyClipboard = user32.NewProc("EmptyClipboard")
	procSetClipboard   = user32.NewProc("SetClipboardData")
	procGetClipboard   = user32.NewProc("GetClipboardData")
	procGlobalAlloc    = kernel32.NewProc("GlobalAlloc")
	procGlobalFree     = kernel32.NewProc("GlobalFree")
	procGlobalLock     = kernel32.NewProc("GlobalLock")
	procGlobalUnlock   = kernel32.NewProc("GlobalUnlock")
	procRtlMoveMemory  = kernel32.NewProc("RtlMoveMemory")
	procLstrlenW       = kernel32.NewProc("lstrlenW")
)

func openClipboardWithRetry() error {
	var openErr error
	for range 10 {
		r, _, err := procOpenClipboard.Call(0)
		if r != 0 {
			return nil
		}
		openErr = err
		time.Sleep(30 * time.Millisecond)
	}
	return fmt.Errorf("OpenClipboard: %w", openErr)
}

// WriteText copies text to the Windows clipboard as CF_UNICODETEXT (UTF-16LE null-terminated).
func WriteText(text string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := openClipboardWithRetry(); err != nil {
		return err
	}
	defer procCloseClipboard.Call()

	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("EmptyClipboard: %w", err)
	}

	encoded := utf16.Encode([]rune(text))
	encoded = append(encoded, 0) // null terminator
	byteLen := uintptr(len(encoded) * 2)

	hMem, _, err := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return fmt.Errorf("GlobalAlloc(%d): %w", byteLen, err)
	}

	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return fmt.Errorf("GlobalLock: %w", err)
	}

	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&encoded[0])), byteLen)
	procGlobalUnlock.Call(hMem)

	if r, _, err := procSetClipboard.Call(cfUnicodeText, hMem); r == 0 {
		// Only free hMem if SetClipboardData failed; once it succeeds, Windows owns the handle.
		procGlobalFree.Call(hMem)
		return fmt.Errorf("SetClipboardData: %w", err)
	}
	return nil
}

// ReadText reads CF_UNICODETEXT from the Windows clipboard and returns it as UTF-8.
func ReadText() (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := openClipboardWithRetry(); err != nil {
		return "", err
	}
	defer procCloseClipboard.Call()

	hMem, _, err := procGetClipboard.Call(cfUnicodeText)
	if hMem == 0 {
		return "", fmt.Errorf("el portapapeles no contiene texto Unicode (%w)", err)
	}

	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return "", fmt.Errorf("GlobalLock: %w", err)
	}
	defer procGlobalUnlock.Call(hMem)

	nChars, _, _ := procLstrlenW.Call(ptr)
	if nChars == 0 {
		return "", nil
	}

	buf := make([]uint16, nChars)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), ptr, nChars*2)
	return string(utf16.Decode(buf)), nil
}
