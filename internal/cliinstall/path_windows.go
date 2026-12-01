package cliinstall

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const windowsEnvironmentKey = `Environment`
const windowsPathValue = "Path"

func (i Installer) pathConfigured() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, windowsEnvironmentKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	value, kind, err := key.GetStringValue(windowsPathValue)
	if err != nil {
		return false
	}
	dir := filepath.Dir(i.Path)
	for _, entry := range splitWindowsPath(value) {
		current := windowsPathDirectory(entry, kind)
		if strings.EqualFold(current, dir) {
			return true
		}
		if filepath.IsAbs(current) {
			if info, err := os.Stat(filepath.Join(current, filepath.Base(i.Path))); err == nil && !info.IsDir() {
				return false
			}
		}
	}
	return false
}

func (i Installer) configurePath(add bool) error {
	changed, err := i.updateWindowsPath(add)
	if changed {
		notifyWindowsEnvironmentChanged()
	}
	return err
}

func (i Installer) updateWindowsPath(add bool) (bool, error) {
	// Stable and Dev can run together but edit the same registry value.
	name, err := windows.UTF16PtrFromString(`Local\com.knothhe.racomi.UserPath`)
	if err != nil {
		return false, err
	}
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return false, err
	}
	defer windows.CloseHandle(mutex)
	// Windows mutexes must be released by the thread that acquired them.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	result, err := windows.WaitForSingleObject(mutex, 5000)
	if err != nil {
		return false, err
	}
	if result != windows.WAIT_OBJECT_0 && result != windows.WAIT_ABANDONED {
		return false, fmt.Errorf("could not acquire Windows PATH update lock (status %d)", result)
	}
	defer windows.ReleaseMutex(mutex)

	key, err := registry.OpenKey(registry.CURRENT_USER, windowsEnvironmentKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if add && errors.Is(err, registry.ErrNotExist) {
		key, _, err = registry.CreateKey(registry.CURRENT_USER, windowsEnvironmentKey, registry.QUERY_VALUE|registry.SET_VALUE)
	}
	if !add && errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer key.Close()
	return i.configureWindowsPath(key, add)
}

// configureWindowsPath preserves the registry value's type and existing raw
// entries. The sidecar identifies only the entry inserted by this installer.
func (i Installer) configureWindowsPath(key registry.Key, add bool) (bool, error) {
	value, kind, err := key.GetStringValue(windowsPathValue)
	if errors.Is(err, registry.ErrNotExist) {
		kind = registry.SZ
	} else if err != nil {
		return false, err
	}
	dir := filepath.Dir(i.Path)
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, "\"\r\n;") {
		return false, errors.New("CLI directory cannot be added to Windows PATH")
	}
	marker := i.Path + ".racomi-path"
	markerContents := []byte("racomi-windows-path-v1\n" + dir)
	previous, err := readRegular(marker)
	owned := err == nil && string(previous) == string(markerContents)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err == nil && !owned {
		return false, errors.New("Existing PATH receipt is unrelated to racomi")
	}

	entries := splitWindowsPath(value)
	if !add {
		if !owned {
			return false, nil
		}
		index := slices.Index(entries, dir)
		if index >= 0 {
			if err := setWindowsPath(key, kind, slices.Delete(entries, index, index+1)); err != nil {
				return false, err
			}
		}
		return index >= 0, os.Remove(marker)
	}

	index := slices.IndexFunc(entries, func(entry string) bool {
		return strings.EqualFold(windowsPathDirectory(entry, kind), dir)
	})
	if index == 0 {
		return false, nil
	}
	entry := dir
	if index >= 0 {
		// Move the existing entry without claiming ownership of it.
		entry = entries[index]
		entries = slices.Delete(entries, index, index+1)
	} else if kind == registry.EXPAND_SZ && strings.ContainsRune(dir, '%') {
		return false, errors.New("CLI directory contains % and cannot be added to an expandable Windows PATH")
	}
	claim := index < 0 && !owned
	if claim {
		if err := atomicWrite(marker, markerContents, 0600); err != nil {
			return false, err
		}
	}
	if err := setWindowsPath(key, kind, append([]string{entry}, entries...)); err != nil {
		if claim {
			err = errors.Join(err, os.Remove(marker))
		}
		return false, err
	}
	return true, nil
}

func setWindowsPath(key registry.Key, kind uint32, entries []string) error {
	value := strings.Join(entries, ";")
	if kind == registry.EXPAND_SZ {
		return key.SetExpandStringValue(windowsPathValue, value)
	}
	return key.SetStringValue(windowsPathValue, value)
}

func windowsPathDirectory(entry string, kind uint32) string {
	entry = strings.Trim(strings.TrimSpace(entry), `"`)
	if kind == registry.EXPAND_SZ {
		if expanded, err := registry.ExpandString(entry); err == nil {
			entry = expanded
		}
	}
	return filepath.Clean(entry)
}

// Keep quoted separators and empty entries byte-for-byte when editing PATH.
func splitWindowsPath(value string) []string {
	if value == "" {
		return nil
	}
	var entries []string
	quoted := false
	start := 0
	for index, char := range value {
		switch char {
		case '"':
			quoted = !quoted
		case ';':
			if !quoted {
				entries = append(entries, value[start:index])
				start = index + 1
			}
		}
	}
	return append(entries, value[start:])
}

var sendWindowsMessageTimeout = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")

func notifyWindowsEnvironmentChanged() {
	const hwndBroadcast = 0xffff
	const wmSettingChange = 0x001a
	const smtoAbortIfHung = 0x0002
	environment, err := windows.UTF16PtrFromString(windowsEnvironmentKey)
	if err != nil {
		return
	}
	// A notification failure does not undo a successfully persisted PATH.
	_, _, _ = sendWindowsMessageTimeout.Call(hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(environment)), smtoAbortIfHung, 100, 0)
}
