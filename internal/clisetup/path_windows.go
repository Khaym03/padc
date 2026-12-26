//go:build windows

package clisetup

import (
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

// AddToPath makes the CLI in dir available in new terminals of the current user.
func AddToPath(dir string) error { return editUserPath(dir, addEntry) }

// RemoveFromPath undoes AddToPath.
func RemoveFromPath(dir string) error { return editUserPath(dir, removeEntry) }

func editUserPath(dir string, edit func(path, dir string) (string, bool)) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()

	cur, kind, err := key.GetStringValue("Path")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err // Never replace a PATH that could not be read.
	}
	next, changed := edit(cur, dir)
	if !changed {
		return nil
	}
	if kind == registry.SZ {
		err = key.SetStringValue("Path", next)
	} else {
		err = key.SetExpandStringValue("Path", next) // Keeps entries such as %USERPROFILE%\bin working.
	}
	if err != nil {
		return err
	}
	announceEnvironmentChange()
	return nil
}

// announceEnvironmentChange lets Explorer notice the new PATH without signing out.
func announceEnvironmentChange() {
	const (
		hwndBroadcast   = 0xffff
		wmSettingChange = 0x001a
		smtoAbortIfHung = 0x0002
	)
	name, err := syscall.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	send := syscall.NewLazyDLL("user32.dll").NewProc("SendMessageTimeoutW")
	_, _, _ = send.Call(hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(name)), smtoAbortIfHung, 2000, 0)
}
