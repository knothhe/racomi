package cliinstall

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"racomi/internal/buildinfo"
)

// Run with -tags bundledcli after building a native application. This verifies
// that the bytes offered by Settings form an executable client after installation.
func TestBundledClientInstallation(t *testing.T) {
	if len(bundledCLI) == 0 {
		t.Skip("no bundled client in ordinary source tests")
	}
	name := "racomi"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	i := Installer{Path: filepath.Join(t.TempDir(), "bin", name), Payload: bundledCLI}
	if _, err := i.Install(); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(i.Path, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("installed CLI failed: %v %s", err, out)
	}
	var info buildinfo.Info
	if err := json.Unmarshal(out, &info); err != nil {
		t.Fatal(err)
	}
	command := "racomi"
	if info.Channel == "dev" {
		command = "racomi-dev"
	}
	out, err = exec.Command(i.Path, "--help").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Usage: "+command+" ") || strings.Contains(string(out), command+"-cli") {
		t.Fatalf("installed client help has wrong command: %v %s", err, out)
	}
	if _, err := i.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(i.Path); !os.IsNotExist(err) {
		t.Fatalf("uninstall: %v", err)
	}
}
