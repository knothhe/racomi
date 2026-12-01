//go:build !windows

package cliinstall

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestShellPathRepairForExistingCLI(t *testing.T) {
	for _, name := range []string{"zsh", "bash"} {
		t.Run(name, func(t *testing.T) {
			shell, err := exec.LookPath(name)
			if err != nil {
				t.Skip(err)
			}
			home := t.TempDir()
			t.Setenv("SHELL", shell)
			t.Setenv("ZDOTDIR", home)
			t.Setenv("XDG_CONFIG_HOME", home)
			startup := filepath.Join(home, "."+name+"rc")
			original := []byte("# user's startup settings\nexport KEEP=1")
			dotfile := filepath.Join(home, "dotfile")
			if err := os.WriteFile(dotfile, original, 0640); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(dotfile, startup); err != nil {
				t.Fatal(err)
			}

			i := Installer{Path: filepath.Join(home, "a 'cli' $bin", "racomi"), Payload: []byte("#!/bin/sh\n")}
			// A previously installed CLI has valid executable ownership but
			// did not persist its PATH configuration.
			if _, err := i.Install(); err != nil {
				t.Fatal(err)
			}
			i.home = home
			if got, err := i.Status(); err != nil || !got.Installed || got.PathConfigured {
				t.Fatalf("status before repair: %+v %v", got, err)
			}
			for range 2 {
				if got, err := i.Install(); err != nil || !got.Installed || !got.PathConfigured {
					t.Fatalf("repair: %+v %v", got, err)
				}
			}

			// Include the same CLI directory in the inherited PATH twice.
			// Both login and interactive startup must put it first once.
			dir := filepath.Dir(i.Path)
			for _, options := range []string{"-lc", "-ic"} {
				cmd := exec.Command(shell, options, `printf '%s\n' "$PATH"`)
				cmd.Env = []string{"HOME=" + home, "ZDOTDIR=" + home, "PATH=/usr/bin:" + dir + ":/bin:" + dir, "TERM=dumb"}
				out, err := cmd.Output()
				got := strings.Split(strings.TrimSpace(string(out)), ":")
				count := 0
				for _, entry := range got {
					if entry == dir {
						count++
					}
				}
				if err != nil || got[0] != dir || count != 1 {
					t.Fatalf("%s %s did not put CLI first once: %q %v", name, options, out, err)
				}
			}
			if _, err := i.Uninstall(); err != nil {
				t.Fatal(err)
			}
			if target, err := os.Readlink(startup); err != nil || target != dotfile {
				t.Fatalf("startup symlink replaced: %q %v", target, err)
			}
			if data, err := os.ReadFile(dotfile); err != nil || string(data) != string(original) {
				t.Fatalf("user settings changed: %q %v", data, err)
			}
			if info, err := os.Stat(dotfile); err != nil || info.Mode().Perm() != 0640 {
				t.Fatalf("dotfile permissions changed: %v %v", info, err)
			}
		})
	}
}

func TestPATHCleanupPreservesOtherChannel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SHELL", "/bin/zsh")
	t.Setenv("ZDOTDIR", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte("export KEEP=1"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "unavailable"), filepath.Join(home, ".bash_profile")); err != nil {
		t.Fatal(err)
	}
	stable := Installer{Path: filepath.Join(home, "stable", "bin", "racomi"), home: home}
	dev := Installer{Path: filepath.Join(home, "dev", "bin", "racomi-dev"), home: home}
	for _, cli := range []Installer{stable, dev} {
		if err := cli.configurePath(true); err != nil {
			t.Fatal(err)
		}
	}
	if err := stable.configurePath(false); err != nil {
		t.Fatal(err)
	}
	if stable.pathConfigured() || !dev.pathConfigured() {
		t.Fatal("uninstall removed the wrong PATH blocks")
	}
}
