//go:build windows

package hotkey

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	hotkeyID    = 1
	modControl  = 0x0002
	modShift    = 0x0004
	modNoRepeat = 0x4000
	vkSpace     = 0x20
	wmHotkey    = 0x0312
	wmQuit      = 0x0012
)

var (
	user32                 = syscall.NewLazyDLL("user32.dll")
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procRegisterHotKey     = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey   = user32.NewProc("UnregisterHotKey")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procPostThreadMessageW = user32.NewProc("PostThreadMessageW")
	procGetCurrentThreadID = kernel32.NewProc("GetCurrentThreadId")
)

type winPoint struct{ X, Y int32 }

type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type regResult struct {
	tid uint32
	err error
}

type windowsListener struct {
	mu      sync.Mutex
	running bool
	tid     uint32
	done    chan struct{}
}

// NewWindows returns a Win32 RegisterHotKey controller for Ctrl+Shift+Space.
func NewWindows() Controller {
	return &windowsListener{}
}

func (l *windowsListener) Supported() bool { return true }
func (l *windowsListener) Combo() string   { return DefaultCombo }

func (l *windowsListener) Start(onTrigger func()) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running {
		return nil
	}

	ready := make(chan regResult, 1)
	done := make(chan struct{})

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)

		tidRaw, _, _ := procGetCurrentThreadID.Call()
		tid := uint32(tidRaw)

		r, _, callErr := procRegisterHotKey.Call(0, hotkeyID, modControl|modShift|modNoRepeat, vkSpace)
		if r == 0 {
			ready <- regResult{err: fmt.Errorf("could not register %s (it may be in use by another app): %w", DefaultCombo, callErr)}
			return
		}
		defer procUnregisterHotKey.Call(0, hotkeyID)

		ready <- regResult{tid: tid}

		var msg winMsg
		for {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ret) <= 0 {
				return
			}
			if msg.Message == wmHotkey && msg.WParam == hotkeyID && onTrigger != nil {
				go onTrigger()
			}
		}
	}()

	res := <-ready
	if res.err != nil {
		<-done
		return res.err
	}
	l.running = true
	l.tid = res.tid
	l.done = done
	return nil
}

func (l *windowsListener) Stop() error {
	l.mu.Lock()
	if !l.running {
		l.mu.Unlock()
		return nil
	}
	tid := l.tid
	done := l.done
	l.running = false
	l.tid = 0
	l.done = nil
	l.mu.Unlock()

	_, _, _ = procPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
	<-done
	return nil
}
