//go:build embedcli && (windows || server)

package main

import _ "embed"

// embeddedCLI is the padc.exe built just before the app; see scripts/build-desktop.ps1.
//
//go:embed embedded/padc.exe
var embeddedCLI []byte
