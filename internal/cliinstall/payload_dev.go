//go:build !bundledcli

package cliinstall

// Ordinary go test/go run need no generated binary. Packaged builds opt in.
var bundledCLI []byte
