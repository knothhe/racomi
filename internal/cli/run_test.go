package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCommandsBindTypedArguments(t *testing.T) {
	for _, test := range []struct {
		name, method, want string
		args               []string
		input              string
	}{
		{"preview defaults", "Preview", `["owner/repo","",""]`, []string{"discover", "preview", "owner/repo"}, ""},
		{"named preview ref", "Preview", `["owner/repo","release","skills"]`, []string{"discover", "preview", "owner/repo", "--subpath", "skills", "--ref", "release"}, ""},
		{"list default page", "ListSkills", `[0]`, []string{"discover", "list"}, ""},
		{"multiple skills", "UpdateSkills", `[["skill-a","skill-b"]]`, []string{"skills", "update", "skill-a", "skill-b"}, ""},
		{"install preview", "Install", `["preview-id",["skills/a","skills/b"]]`, []string{"skills", "install", "preview-id", "skills/a", "skills/b"}, ""},
		{"source subscription", "SyncSource", `["source-id","revision",[]]`, []string{"sources", "sync", "source-id", "revision"}, ""},
		{"source paths", "SyncSource", `["source-id","revision",["skills/a","skills/b"]]`, []string{"sources", "sync", "source-id", "revision", "skills/a", "skills/b"}, ""},
		{"selection", "SetProjectSelectionWithSources", `["project-id",["skill-a"],["preset-a"],[]]`, []string{"projects", "select", "project-id", "--skills", `["skill-a"]`, "--presets", `["preset-a"]`}, ""},
		{"clear selection", "SetProjectSelectionWithSources", `["project-id",[],[],[]]`, []string{"projects", "select", "project-id"}, ""},
		{"input patch", "SaveSettingsPatch", `[{"theme":"dark"},false]`, []string{"settings", "set", "--input", "-"}, `{"theme":"dark"}`},
		{"bool", "SetLightweight", `[false]`, []string{"app", "lightweight", "false"}, ""},
		{"args array", "SetGlobalSelectionsWithSources", `[["codex-user"],["skill-a"],[],[]]`, []string{"global", "select-many", "--args", `[["codex-user"],["skill-a"],[],[]]`}, ""},
		{"args stdin", "SaveSourceChecked", `[{"name":"Tools"},null]`, []string{"sources", "save-checked", "--args-file", "-"}, `[{"name":"Tools"},null]`},
		{"literal option query", "Search", `["--help"]`, []string{"discover", "search", "--", "--help"}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			called := false
			call := func(_ context.Context, _ string, method string, args []json.RawMessage) (json.RawMessage, error) {
				called = true
				if method != test.method {
					t.Fatalf("method = %s, want %s", method, test.method)
				}
				actual, err := json.Marshal(args)
				if err != nil {
					t.Fatal(err)
				}
				var got, want any
				if err = json.Unmarshal(actual, &got); err != nil {
					t.Fatal(err)
				}
				if err = json.Unmarshal([]byte(test.want), &want); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("args = %s, want %s", actual, test.want)
				}
				return json.RawMessage(`{"ok":true}`), nil
			}
			if code := run(context.Background(), test.args, strings.NewReader(test.input), &stdout, &stderr, call); code != 0 {
				t.Fatalf("exit %d: %s", code, &stderr)
			}
			if !called || stderr.Len() != 0 || !json.Valid(stdout.Bytes()) {
				t.Fatalf("called %v, stdout %q, stderr %q", called, &stdout, &stderr)
			}
		})
	}
}

func TestUsageErrorsNeverCallService(t *testing.T) {
	for _, args := range [][]string{
		{"bogus"},
		{"projects", "force-apply", "id", "--input", "-"},
		{"skills", "remove", "id"},
		{"snapshots", "restore", "id"},
		{"settings", "set", "--input", "-"},
		{"app", "lightweight", "yes"},
		{"skills", "update", "--ids", `[1]`},
		{"discover", "list", "1.5"},
		{"projects", "apply"},
		{"projects", "apply", "id", "extra"},
		{"projects", "apply", "id", "--typo", "value"},
		{"projects", "apply", "id", "--timeout", "0s"},
		{"projects", "apply", "id", "--raw"},
		{"projects", "apply", "id", "--args", `["other"]`},
		{"projects", "apply", "--args", `[]`},
		{"projects", "apply", "--args", `[1]`},
		{"projects", "apply", "--args", `null`},
		{"projects", "apply", "--input", "-"},
		{"projects", "apply", "--id", "a", "--id", "b"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			call := func(context.Context, string, string, []json.RawMessage) (json.RawMessage, error) {
				t.Fatal("invalid invocation called the service")
				return nil, nil
			}
			if code := run(context.Background(), args, strings.NewReader("invalid JSON"), &stdout, &stderr, call); code != 2 || stdout.Len() != 0 || stderr.Len() == 0 {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, &stdout, &stderr)
			}
		})
	}
}

func TestForceApplySendsExactReviewedPlan(t *testing.T) {
	reviewed := `{"targetId":"project-id","directories":[{"path":"/tmp/project/.agents/skills","fingerprint":"reviewed-fingerprint","overwrite":["/tmp/project/.agents/skills/example"]}]}`
	file := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(file, []byte(reviewed), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	call := func(_ context.Context, _ string, method string, args []json.RawMessage) (json.RawMessage, error) {
		calls++
		if method != "ForceApplyProject" || len(args) != 2 || string(args[1]) != reviewed {
			t.Fatalf("must send reviewed bytes without fresh planning: %s %s", method, args)
		}
		return nil, errors.New("reviewed plan changed")
	}
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"projects", "force-apply", "project-id", "--input", file, "--yes"}, nil, &stdout, &stderr, call); code != 1 || calls != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "reviewed plan changed") {
		t.Fatalf("exit %d, calls %d, stdout %q, stderr %q", code, calls, &stdout, &stderr)
	}
}

func TestReadProjectionDoesNotSendLocalLookupID(t *testing.T) {
	call := func(_ context.Context, _ string, method string, args []json.RawMessage) (json.RawMessage, error) {
		if method != "GetState" || len(args) != 0 {
			t.Fatalf("%s %v", method, args)
		}
		return json.RawMessage(`{"state":{"skills":[{"id":"first"},{"id":"second","name":"Selected"}]}}`), nil
	}
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"skills", "show", "second"}, nil, &stdout, &stderr, call); code != 0 || !strings.Contains(stdout.String(), "Selected") || strings.Contains(stdout.String(), "first") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, &stdout, &stderr)
	}
	stdout.Reset()
	if code := run(context.Background(), []string{"skills", "show", "missing"}, nil, &stdout, &stderr, call); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "not found") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, &stdout, &stderr)
	}
}

func TestHelpVersionAndSkillHelpAreOffline(t *testing.T) {
	for _, args := range [][]string{nil, {"--help"}, {"projects", "--help"}, {"help", "projects", "force-apply"}, {"--version"}, {"skill", "--help"}} {
		var stdout, stderr bytes.Buffer
		call := func(context.Context, string, string, []json.RawMessage) (json.RawMessage, error) {
			t.Fatal("offline command called desktop")
			return nil, nil
		}
		if code := run(context.Background(), args, nil, &stdout, &stderr, call); code != 0 || stdout.Len() == 0 || stderr.Len() != 0 {
			t.Fatalf("%v: exit %d, stdout %q, stderr %q", args, code, &stdout, &stderr)
		}
	}
}

func TestProfileTimeoutAndRelativeFile(t *testing.T) {
	t.Setenv("RACOMI_DATA_DIR", t.TempDir())
	profile := t.TempDir()
	call := func(ctx context.Context, root, method string, args []json.RawMessage) (json.RawMessage, error) {
		if root != profile || method != "ExportBackup" {
			t.Fatalf("root %s, method %s", root, method)
		}
		var path string
		if err := json.Unmarshal(args[0], &path); err != nil || !filepath.IsAbs(path) || filepath.Base(path) != "backup.zip" {
			t.Fatalf("path %s", args[0])
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 2*time.Second {
			t.Fatal("timeout was not applied")
		}
		return mustJSON(path), nil
	}
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"--data-dir", profile, "backup", "export", "backup.zip", "--timeout=2s", "--raw"}, nil, &stdout, &stderr, call); code != 0 || !strings.HasSuffix(stdout.String(), "backup.zip\n") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, &stdout, &stderr)
	}
}

func TestPrivateInputDoesNotAppearInOutput(t *testing.T) {
	secret := "not-for-terminal-history"
	call := func(_ context.Context, _ string, method string, args []json.RawMessage) (json.RawMessage, error) {
		if method != "SaveCloudSyncConfig" || !bytes.Contains(args[0], []byte(secret)) {
			t.Fatal("private stdin was not passed to service")
		}
		return json.RawMessage(`{"configured":true}`), nil
	}
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"cloud", "configure", "--input", "-"}, strings.NewReader(`{"secretAccessKey":"`+secret+`"}`), &stdout, &stderr, call); code != 0 || strings.Contains(stdout.String()+stderr.String(), secret) {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, &stdout, &stderr)
	}
}

func TestOversizedInputRejectedBeforeRPC(t *testing.T) {
	_, err := readInput("-", io.LimitReader(zeroReader{}, maxInputBytes+1))
	if err == nil || !strings.Contains(err.Error(), "4 MiB") {
		t.Fatalf("got %v", err)
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}
