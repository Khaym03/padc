//go:build windows && !server

package main

import "github.com/Khaym03/padc/internal/desktop"

func configurePlatform(*desktop.Options) {}
