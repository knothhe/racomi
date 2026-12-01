package cliinstall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestWindowsPATHKeepsRegistryTypeAndUnownedEntries(t *testing.T) {
	for _, test := range []struct {
		name     string
		kind     uint32
		existing bool
	}{
		{"plain", registry.SZ, false},
		{"expandable", registry.EXPAND_SZ, false},
		{"preexisting", registry.EXPAND_SZ, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			name := `Software\racomi-cli-test-` + filepath.Base(filepath.Dir(dir))
			key, existed, err := registry.CreateKey(registry.CURRENT_USER, name, registry.QUERY_VALUE|registry.SET_VALUE)
			if err != nil {
				t.Fatal(err)
			}
			if existed {
				key.Close()
				t.Fatal("test registry key already exists")
			}
			t.Cleanup(func() {
				key.Close()
				if err := registry.DeleteKey(registry.CURRENT_USER, name); err != nil {
					t.Error(err)
				}
			})
			i := Installer{Path: filepath.Join(dir, "racomi.exe")}
			original := `C:\Tools;"C:\Quoted;Path";;%UNEXPANDED_RACOMI_PATH%\bin;`
			entries := splitWindowsPath(original)
			front := dir
			if test.existing {
				front = `"` + strings.ToUpper(dir) + `"`
				entries = append(entries, front)
			}
			if err := setWindowsPath(key, test.kind, entries); err != nil {
				t.Fatal(err)
			}
			assertValue := func(want string) {
				t.Helper()
				value, kind, err := key.GetStringValue(windowsPathValue)
				if err != nil || kind != test.kind || value != want {
					t.Fatalf("PATH = (%q, %d, %v), want (%q, %d)", value, kind, err, want, test.kind)
				}
			}
			if changed, err := i.configureWindowsPath(key, true); err != nil || !changed {
				t.Fatalf("add PATH: %v, %v", changed, err)
			}
			assertValue(front + ";" + original)
			if changed, err := i.configureWindowsPath(key, true); err != nil || changed {
				t.Fatalf("duplicate add: %v, %v", changed, err)
			}
			if changed, err := i.configureWindowsPath(key, false); err != nil || changed == test.existing {
				t.Fatalf("remove PATH: %v, %v", changed, err)
			}
			if test.existing {
				original = front + ";" + original
			}
			assertValue(original)
			if _, err := os.Lstat(i.Path + ".racomi-path"); !os.IsNotExist(err) {
				t.Fatalf("PATH receipt remains: %v", err)
			}
		})
	}
}
