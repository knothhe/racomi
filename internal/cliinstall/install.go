// Package cliinstall manages only explicitly requested, per-user CLI copies.
package cliinstall

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"

	"racomi/internal/buildinfo"
)

type Status struct {
	Command         string `json:"command"`
	Path            string `json:"path"`
	Installed       bool   `json:"installed"`
	Available       bool   `json:"available"`
	UpdateAvailable bool   `json:"updateAvailable"`
	OnPath          bool   `json:"onPath"`
	PathConfigured  bool   `json:"pathConfigured"`
	Conflict        string `json:"conflict"`
}

type Installer struct {
	Path    string
	Payload []byte
	home    string
}
type receipt struct {
	ManagedBy string `json:"managedBy"`
	SHA256    string `json:"sha256"`
}

var mutation sync.Mutex

func Current() (Installer, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Installer{}, err
	}
	name := buildinfo.DataDirectoryName()
	// Keep the optional command separate from identically named desktop
	// executables/launchers. Installation never replaces the desktop application.
	base := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(base) {
		base = filepath.Join(home, ".local", "share")
	}
	dir := filepath.Join(base, name, "bin")
	if runtime.GOOS == "windows" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			return Installer{}, errors.New("LOCALAPPDATA is not configured")
		}
		dir = filepath.Join(base, buildinfo.DataDirectoryName(), "bin")
		name += ".exe"
	}
	return Installer{Path: filepath.Join(dir, name), Payload: bundledCLI, home: home}, nil
}
func digest(data []byte) string         { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }
func (i Installer) receiptPath() string { return i.Path + ".racomi-install.json" }
func readRegular(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing a non-regular file: %s", path)
	}
	return os.ReadFile(path)
}
func (i Installer) Status() (Status, error) {
	mutation.Lock()
	defer mutation.Unlock()
	return i.status()
}

func (i Installer) status() (Status, error) {
	s := Status{Command: filepath.Base(i.Path), Path: i.Path, Available: len(i.Payload) > 0}
	// Being present somewhere in PATH is not enough: a GUI launcher earlier in
	// PATH can shadow the CLI. Compare the command the OS actually resolves.
	if resolved, err := exec.LookPath(s.Command); err == nil {
		actual, actualErr := os.Stat(resolved)
		expected, expectedErr := os.Stat(i.Path)
		s.OnPath = actualErr == nil && expectedErr == nil && os.SameFile(actual, expected)
	}
	data, err := readRegular(i.Path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		s.Conflict = err.Error()
		return s, nil
	}
	raw, err := readRegular(i.receiptPath())
	if err != nil {
		s.Conflict = "Existing command is not managed by racomi"
		return s, nil
	}
	var r receipt
	if json.Unmarshal(raw, &r) != nil || r.ManagedBy != "racomi-cli-installer-v1" || r.SHA256 != digest(data) {
		s.Conflict = "Existing command was changed outside racomi"
		return s, nil
	}
	s.Installed = true
	s.UpdateAvailable = s.Available && r.SHA256 != digest(i.Payload)
	s.PathConfigured = i.home != "" && i.pathConfigured()
	return s, nil
}
func (i Installer) Install() (Status, error) {
	mutation.Lock()
	defer mutation.Unlock()
	s, err := i.status()
	if err != nil {
		return s, err
	}
	if s.Conflict != "" {
		return s, errors.New(s.Conflict)
	}
	if s.Installed && !s.UpdateAvailable {
		return i.finishInstall()
	}
	if !s.Available {
		return s, errors.New("CLI is not bundled in this build; build the packaged application first")
	}
	if err = os.MkdirAll(filepath.Dir(i.Path), 0755); err != nil {
		return s, err
	}
	// An unrelated receipt is protected even when its executable is absent.
	oldReceipt, receiptErr := readRegular(i.receiptPath())
	if receiptErr != nil && !errors.Is(receiptErr, os.ErrNotExist) {
		return s, receiptErr
	}
	if receiptErr == nil && !s.Installed {
		var r receipt
		if json.Unmarshal(oldReceipt, &r) != nil || r.ManagedBy != "racomi-cli-installer-v1" {
			return s, errors.New("Existing installer receipt is unrelated to racomi")
		}
	}
	oldBinary, _ := readRegular(i.Path)
	if err = atomicWrite(i.Path, i.Payload, 0755); err != nil {
		return s, err
	}
	raw, _ := json.Marshal(receipt{ManagedBy: "racomi-cli-installer-v1", SHA256: digest(i.Payload)})
	if err = atomicWrite(i.receiptPath(), raw, 0600); err != nil {
		if s.Installed {
			_ = atomicWrite(i.Path, oldBinary, 0755)
		} else {
			_ = os.Remove(i.Path)
		}
		return s, err
	}
	return i.finishInstall()
}

func (i Installer) finishInstall() (Status, error) {
	if i.home != "" {
		if err := i.configurePath(true); err != nil {
			// The command and receipt are already valid. The user can retry PATH
			// setup without replacing the executable.
			status, _ := i.status()
			return status, fmt.Errorf("configure CLI PATH: %w", err)
		}
	}
	return i.status()
}
func (i Installer) Uninstall() (Status, error) {
	mutation.Lock()
	defer mutation.Unlock()
	s, err := i.status()
	if err != nil {
		return s, err
	}
	if s.Conflict != "" {
		return s, errors.New(s.Conflict)
	}
	if !s.Installed {
		return s, nil
	}
	if i.home != "" {
		if err := i.configurePath(false); err != nil {
			return s, fmt.Errorf("remove CLI PATH setup: %w", err)
		}
	}
	if err = os.Remove(i.Path); err != nil {
		return s, err
	}
	if err = os.Remove(i.receiptPath()); err != nil {
		return s, err
	}
	return i.status()
}
func atomicWrite(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".racomi-cli-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
