//go:build windows && !server

package main

import (
	"github.com/Khaym03/padc/internal/desktop"
	"github.com/Khaym03/padc/internal/hotkey"
)

func configurePlatform(o *desktop.Options) {
	o.Hotkey = hotkey.NewWindows()
}
