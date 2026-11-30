package cliinstall

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"racomi/internal/buildinfo"
)

func TestExplicitInstallUpdateUninstall(t *testing.T) {
	i := Installer{Path: filepath.Join(t.TempDir(), "bin", "racomi"), Payload: []byte("first")}
	s, err := i.Status()
	if err != nil || s.Installed || !s.Available {
		t.Fatalf("status: %+v %v", s, err)
	}
	if _, err = os.Stat(filepath.Dir(i.Path)); !os.IsNotExist(err) {
		t.Fatal("status must not create directories")
	}
	s, err = i.Install()
	if err != nil || !s.Installed || s.UpdateAvailable {
		t.Fatalf("install: %+v %v", s, err)
	}
	i.Payload = []byte("second")
	s, err = i.Status()
	if err != nil || !s.UpdateAvailable {
		t.Fatalf("update status: %+v %v", s, err)
	}
	old, _ := os.ReadFile(i.Path)
	if string(old) != "first" {
		t.Fatal("status silently upgraded CLI")
	}
	if _, err = i.Install(); err != nil {
		t.Fatal(err)
	}
	current, _ := os.ReadFile(i.Path)
	if string(current) != "second" {
		t.Fatal("explicit update failed")
	}
	s, err = i.Uninstall()
	if err != nil || s.Installed {
		t.Fatalf("uninstall: %+v %v", s, err)
	}
}

func TestChannelCommandLocationDoesNotReplaceDesktop(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "data"))
	old := buildinfo.Channel
	t.Cleanup(func() { buildinfo.Channel = old })
	for _, channel := range []string{"dev", "stable", "preview"} {
		buildinfo.Channel = channel
		i, err := Current()
		if err != nil {
			t.Fatal(err)
		}
		name := "racomi"
		if channel == "dev" {
			name = "racomi-dev"
		}
		filename := name
		if runtime.GOOS == "windows" {
			filename += ".exe"
		}
		if want := filepath.Join(home, "data", name, "bin", filename); i.Path != want {
			t.Fatalf("%s: got %s, want %s", channel, i.Path, want)
		}
		if _, err := os.Stat(filepath.Dir(i.Path)); !os.IsNotExist(err) {
			t.Fatal("Current must not create installation directories")
		}
	}
}

func TestPATHMustResolveCLIInsteadOfDesktopLauncher(t *testing.T) {
	root := t.TempDir()
	name := "racomi-dev"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	desktopDir, cliDir := filepath.Join(root, "desktop"), filepath.Join(root, "cli")
	if err := os.MkdirAll(desktopDir, 0755); err != nil {
		t.Fatal(err)
	}
	desktopPath := filepath.Join(desktopDir, name)
	if err := os.WriteFile(desktopPath, []byte("desktop"), 0755); err != nil {
		t.Fatal(err)
	}
	i := Installer{Path: filepath.Join(cliDir, name), Payload: []byte("CLI")}
	t.Setenv("PATH", desktopDir+string(os.PathListSeparator)+cliDir)
	s, err := i.Install()
	if err != nil || !s.Installed || s.OnPath {
		t.Fatalf("shadowed CLI: %+v %v", s, err)
	}
	t.Setenv("PATH", cliDir+string(os.PathListSeparator)+desktopDir)
	s, err = i.Status()
	if err != nil || !s.OnPath {
		t.Fatalf("prepended CLI: %+v %v", s, err)
	}
	if _, err := i.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if contents, err := os.ReadFile(desktopPath); err != nil || string(contents) != "desktop" {
		t.Fatalf("desktop was changed: %q %v", contents, err)
	}
}
func TestPreservesUnrelatedOrEditedCommands(t *testing.T) {
	for _, managed := range []bool{false, true} {
		t.Run(map[bool]string{false: "unrelated", true: "modified"}[managed], func(t *testing.T) {
			i := Installer{Path: filepath.Join(t.TempDir(), "racomi"), Payload: []byte("ours")}
			if managed {
				if _, err := i.Install(); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(i.Path, []byte("theirs"), 0755); err != nil {
				t.Fatal(err)
			}
			if _, err := i.Install(); err == nil {
				t.Fatal("overwrote existing command")
			}
			if _, err := i.Uninstall(); err == nil {
				t.Fatal("removed existing command")
			}
			got, _ := os.ReadFile(i.Path)
			if string(got) != "theirs" {
				t.Fatal("existing content changed")
			}
		})
	}
}
func TestRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	i := Installer{Path: filepath.Join(dir, "racomi"), Payload: []byte("ours")}
	if err := os.Symlink(target, i.Path); err != nil {
		t.Skip(err)
	}
	if _, err := i.Install(); err == nil {
		t.Fatal("replaced symlink")
	}
	if _, err := i.Uninstall(); err == nil {
		t.Fatal("removed symlink")
	}
}
