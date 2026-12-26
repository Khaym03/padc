//go:build !embedcli && (windows || server)

package main

// embeddedCLI is empty in development builds.
var embeddedCLI []byte
