//go:build bundledcli

package cliinstall

import _ "embed"

//go:embed payload/racomi-cli.bin
var bundledCLI []byte
