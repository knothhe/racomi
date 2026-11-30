package cliskill

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"racomi/internal/buildinfo"
)

func invoke(t *testing.T, parent, action string, flags ...string) (Status, error) {
	t.Helper()
	var out bytes.Buffer
	args := append([]string{action, "--dir", parent}, flags...)
	err := Run(args, strings.NewReader(""), &out)
	var status Status
	if err == nil {
		if err := json.Unmarshal(out.Bytes(), &status); err != nil {
			t.Fatalf("decode status: %v (%s)", err, out.String())
		}
	}
	return status, err
}

func TestInstallUpdateAndStatus(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "skills")
	status, err := invoke(t, parent, "status")
	if err != nil || status.Installed {
		t.Fatalf("missing status: %+v %v", status, err)
	}
	if _, err := os.Stat(parent); !os.IsNotExist(err) {
		t.Fatal("status created destination")
	}
	if _, err := invoke(t, parent, "install"); err == nil {
		t.Fatal("install without consent succeeded")
	}
	if _, err := os.Stat(parent); !os.IsNotExist(err) {
		t.Fatal("cancelled installation created destination")
	}
	status, err = invoke(t, parent, "install", "--yes")
	if err != nil || !status.Installed || !status.Managed || !status.UpToDate || status.Modified {
		t.Fatalf("install: %+v %v", status, err)
	}
	content, err := os.ReadFile(filepath.Join(status.Path, "SKILL.md"))
	if err != nil || !bytes.Contains(content, []byte("name: racomi")) {
		t.Fatalf("installed content: %v", err)
	}
	if _, err := invoke(t, parent, "install", "--yes"); err == nil {
		t.Fatal("reinstall overwrote destination")
	}
	oldVersion := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = oldVersion })
	buildinfo.Version = "test-new-version"
	status, err = invoke(t, parent, "status")
	if err != nil || status.UpToDate {
		t.Fatalf("new bundle status: %+v %v", status, err)
	}
	status, err = invoke(t, parent, "update", "--yes")
	if err != nil || status.Version != "test-new-version" || !status.UpToDate {
		t.Fatalf("update: %+v %v", status, err)
	}
	if _, err := invoke(t, parent, "update", "--yes"); err != nil {
		t.Fatalf("idempotent update: %v", err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 1 || entries[0].Name() != "racomi" {
		t.Fatalf("temporary files remain: %+v %v", entries, err)
	}
}

func TestProtectEditsAndUnknownFiles(t *testing.T) {
	parent := t.TempDir()
	status, err := invoke(t, parent, "install", "--yes")
	if err != nil {
		t.Fatal(err)
	}
	document := filepath.Join(status.Path, "SKILL.md")
	if err := os.WriteFile(document, []byte("my local edits"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke(t, parent, "update", "--yes"); err == nil || !strings.Contains(err.Error(), "edited") {
		t.Fatalf("edit protection: %v", err)
	}
	data, _ := os.ReadFile(document)
	if string(data) != "my local edits" {
		t.Fatal("edits lost")
	}
	status, err = invoke(t, parent, "update", "--yes", "--force")
	if err != nil || !status.UpToDate {
		t.Fatalf("explicit overwrite: %+v %v", status, err)
	}
	unknown := filepath.Join(status.Path, "notes.txt")
	if err := os.WriteFile(unknown, []byte("keep me"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke(t, parent, "update", "--yes", "--force"); err == nil || !strings.Contains(err.Error(), "unmanaged") {
		t.Fatalf("unknown file protection: %v", err)
	}
	data, _ = os.ReadFile(unknown)
	if string(data) != "keep me" {
		t.Fatal("unknown file lost")
	}
}

func TestProtectUnmanagedDestinations(t *testing.T) {
	for _, managed := range []bool{false, true} {
		t.Run(map[bool]string{false: "unmanaged", true: "symlink"}[managed], func(t *testing.T) {
			parent := t.TempDir()
			target := filepath.Join(parent, "racomi")
			if managed {
				external := t.TempDir()
				if err := os.WriteFile(filepath.Join(external, "SKILL.md"), []byte("external"), 0644); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(external, target); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			} else {
				if err := os.Mkdir(target, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(target, "SKILL.md"), []byte("unmanaged"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := invoke(t, parent, "update", "--yes", "--force"); err == nil {
				t.Fatal("unmanaged or symlink destination replaced")
			}
			if _, err := os.Stat(filepath.Join(target, "SKILL.md")); err != nil {
				t.Fatal("existing data lost:", err)
			}
		})
	}
}

func TestProtectNestedSymlinksAndMetadata(t *testing.T) {
	parent := t.TempDir()
	status, err := invoke(t, parent, "install", "--yes")
	if err != nil {
		t.Fatal(err)
	}
	document := filepath.Join(status.Path, "SKILL.md")
	if err := os.Remove(document); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(t.TempDir(), "external.md")
	if err := os.WriteFile(external, []byte("external"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, document); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := invoke(t, parent, "update", "--yes", "--force"); err == nil {
		t.Fatal("nested symlink accepted")
	}
	data, _ := os.ReadFile(external)
	if string(data) != "external" {
		t.Fatal("symlink target changed")
	}
	if err := os.Remove(document); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(status.Path, manifestName), []byte(`{"owner":"racomi-cli/skill","files":{"../outside":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke(t, parent, "update", "--yes", "--force"); err == nil {
		t.Fatal("traversal metadata accepted")
	}
}

func TestDestinationAndArguments(t *testing.T) {
	custom := t.TempDir()
	t.Setenv("CODEX_HOME", custom)
	path, err := destination("codex", "")
	if err != nil || path != filepath.Join(custom, "skills", "racomi") {
		t.Fatalf("CODEX_HOME: %s %v", path, err)
	}
	for _, args := range [][]string{{"wrong"}, {"install", "--force"}, {"status", "extra"}, {"status", "--agent", "unknown"}, {"status", "--dir", custom, "--agent", "codex"}, {"status", "--nonsense"}} {
		if err := Run(args, strings.NewReader(""), &bytes.Buffer{}); err == nil {
			t.Fatalf("invalid args accepted: %v", args)
		}
	}
	if err := Run([]string{"update", "--help"}, strings.NewReader(""), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke(t, t.TempDir(), "update", "--yes"); err == nil {
		t.Fatal("update silently installed")
	}
}
