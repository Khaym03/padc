//go:build windows

package watcher

import (
	"context"
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

const (
	fileNotifyChangeFileName  = 0x00000001
	fileNotifyChangeDirName   = 0x00000002
	fileNotifyChangeLastWrite = 0x00000010

	waitObject0  = 0x00000000
	waitTimeout  = 0x00000102
	waitFailed   = 0xFFFFFFFF
	waitInfinite = 0xFFFFFFFF
)

var (
	kernel32                   = syscall.NewLazyDLL("kernel32.dll")
	procFindFirstChangeNotifW  = kernel32.NewProc("FindFirstChangeNotificationW")
	procFindNextChangeNotif    = kernel32.NewProc("FindNextChangeNotification")
	procFindCloseChangeNotif   = kernel32.NewProc("FindCloseChangeNotification")
	procCreateEventW           = kernel32.NewProc("CreateEventW")
	procSetEvent               = kernel32.NewProc("SetEvent")
	procWaitForMultipleObjects = kernel32.NewProc("WaitForMultipleObjects")
)

// Watch uses the native Windows kernel FindFirstChangeNotificationW API with bWatchSubtree=TRUE
// so newly created <FlowGUID> and <Hash> subdirectories inside PAD's Console\Workspace are
// monitored immediately with zero polling CPU overhead.
func Watch(ctx context.Context, root string, debounce time.Duration, onChange func()) error {
	if debounce <= 0 {
		debounce = 400 * time.Millisecond
	}

	rootPtr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return fmt.Errorf("encode watch path: %w", err)
	}

	const filter = fileNotifyChangeFileName | fileNotifyChangeDirName | fileNotifyChangeLastWrite
	changeHandle, _, callErr := procFindFirstChangeNotifW.Call(
		uintptr(unsafe.Pointer(rootPtr)),
		1, // bWatchSubtree = TRUE
		uintptr(filter),
	)
	if syscall.Handle(changeHandle) == syscall.InvalidHandle {
		return fmt.Errorf("FindFirstChangeNotificationW(%q): %w", root, callErr)
	}
	defer procFindCloseChangeNotif.Call(changeHandle)

	// Manual-reset event signaled when ctx is canceled so WaitForMultipleObjects exits immediately.
	stopHandle, _, callErr := procCreateEventW.Call(0, 1, 0, 0)
	if stopHandle == 0 {
		return fmt.Errorf("CreateEventW: %w", callErr)
	}
	defer syscall.CloseHandle(syscall.Handle(stopHandle))

	doneRelay := make(chan struct{})
	defer close(doneRelay)
	go func() {
		select {
		case <-ctx.Done():
			procSetEvent.Call(stopHandle)
		case <-doneRelay:
		}
	}()

	handles := [2]uintptr{stopHandle, changeHandle}
	pending := false

	for {
		timeoutMs := uintptr(waitInfinite)
		if pending {
			timeoutMs = uintptr(max(debounce.Milliseconds(), 1))
		}

		ret, _, waitErr := procWaitForMultipleObjects.Call(
			2,
			uintptr(unsafe.Pointer(&handles[0])),
			0, // bWaitAll = FALSE
			timeoutMs,
		)

		switch ret {
		case waitObject0:
			// Context canceled.
			return nil

		case waitObject0 + 1:
			// Filesystem change detected anywhere under root; reset kernel handle and extend debounce window.
			pending = true
			ok, _, nextErr := procFindNextChangeNotif.Call(changeHandle)
			if ok == 0 {
				return fmt.Errorf("FindNextChangeNotification: %w", nextErr)
			}

		case waitTimeout:
			if pending {
				pending = false
				if ctx.Err() != nil {
					return nil
				}
				onChange()
			}

		case waitFailed:
			return fmt.Errorf("WaitForMultipleObjects: %w", waitErr)

		default:
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("unexpected WaitForMultipleObjects result: 0x%x", ret)
		}
	}
}
