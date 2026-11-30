package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"racomi/internal/cli"
	"racomi/internal/cliapi"
)

func TestCLICommandMethodsExist(t *testing.T) {
	typ := reflect.TypeFor[*Service]()
	for _, command := range cli.Commands {
		if command.Method == "" {
			continue
		}
		method, ok := typ.MethodByName(command.Method)
		if !ok {
			t.Errorf("CLI method %q does not exist", command.Method)
			continue
		}
		offset := 1 // receiver
		if method.Type.NumIn() > 1 && method.Type.In(1) == reflect.TypeFor[context.Context]() {
			offset++
		}
		parameters := len(command.Parameters)
		if command.Lookup != "" {
			parameters--
		}
		if method.Type.NumIn()-offset != parameters {
			t.Errorf("%s has %d CLI parameters but backend expects %d", command.Name, parameters, method.Type.NumIn()-offset)
		}
	}
}

func TestCLIEndpointRoundTrip(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = s.startCLI(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stopCLI)
	call := func(method string, args ...any) json.RawMessage {
		t.Helper()
		raw := []json.RawMessage{}
		for _, arg := range args {
			b, err := json.Marshal(arg)
			if err != nil {
				t.Fatal(err)
			}
			raw = append(raw, b)
		}
		result, err := cliapi.Call(context.Background(), s.store.Root(), method, raw)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	local := t.TempDir()
	if err := os.WriteFile(filepath.Join(local, "SKILL.md"), []byte("---\nname: cli-fixture\ndescription: Local CLI fixture\n---\nUse me.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var preview struct {
		ID         string `json:"id"`
		Candidates []struct {
			Subpath string `json:"subpath"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(call("PreviewLocal", local), &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Candidates) != 1 {
		t.Fatalf("preview = %+v", preview)
	}
	var state AppState
	if err := json.Unmarshal(call("Install", preview.ID, []string{preview.Candidates[0].Subpath}), &state); err != nil {
		t.Fatal(err)
	}
	if len(state.State.Skills) != 1 {
		t.Fatal("CLI import did not persist")
	}
	call("SavePreset", map[string]any{"name": "CLI preset", "skillIds": []string{state.State.Skills[0].ID}})
	current, err := s.GetState()
	if err != nil || len(current.State.Presets) != 1 {
		t.Fatalf("desktop did not see CLI mutation: %v", err)
	}
	terminal := func(input string, want int, args ...string) []byte {
		t.Helper()
		var out, diagnostics bytes.Buffer
		args = append(args, "--data-dir", s.store.Root())
		if code := cli.Run(context.Background(), args, strings.NewReader(input), &out, &diagnostics); code != want {
			t.Fatalf("%v exited %d, want %d: %s", args, code, want, diagnostics.String())
		}
		return out.Bytes()
	}
	projectRoot := t.TempDir()
	projectJSON, _ := json.Marshal(map[string]any{"name": "CLI project", "path": projectRoot, "directoryIds": []string{"agents"}})
	terminal(string(projectJSON), 0, "projects", "save", "--input", "-")
	current, _ = s.GetState()
	projectID := current.Projects[0].ID
	terminal("", 0, "projects", "select", projectID, "--presets", `["`+current.State.Presets[0].ID+`"]`)
	deployment := filepath.Join(projectRoot, ".agents", "skills", "cli-fixture", "SKILL.md")
	if _, err := os.Stat(deployment); !os.IsNotExist(err) {
		t.Fatal("selection deployed without apply")
	}
	terminal("", 0, "projects", "plan", projectID)
	terminal("", 0, "projects", "apply", projectID)
	if _, err := os.Stat(deployment); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(deployment, []byte("user edit"), 0600); err != nil {
		t.Fatal(err)
	}
	terminal("", 1, "projects", "apply", projectID)
	reviewed := terminal("", 0, "projects", "plan", projectID)
	terminal(string(reviewed), 2, "projects", "force-apply", projectID, "--input", "-")
	if err := os.WriteFile(deployment, []byte("new user edit"), 0600); err != nil {
		t.Fatal(err)
	}
	terminal(string(reviewed), 1, "projects", "force-apply", projectID, "--input", "-", "--yes")
	reviewed = terminal("", 0, "projects", "plan", projectID)
	terminal(string(reviewed), 0, "projects", "force-apply", projectID, "--input", "-", "--yes")
	if data, err := os.ReadFile(deployment); err != nil || !bytes.Contains(data, []byte("Use me.")) {
		t.Fatalf("reviewed apply failed: %s %v", data, err)
	}
	if _, err := cliapi.Call(context.Background(), s.store.Root(), "ServiceShutdown", nil); err == nil {
		t.Fatal("internal lifecycle method exposed")
	}
	if _, err := cliapi.Call(context.Background(), s.store.Root(), "SavePreset", []json.RawMessage{json.RawMessage(`{"name":"bad","unknown":true}`)}); err == nil {
		t.Fatal("unknown fields accepted")
	}
	if _, err := cliapi.Call(context.Background(), s.store.Root(), "SavePreset", []json.RawMessage{json.RawMessage(`null`)}); err == nil {
		t.Fatal("null struct accepted")
	}
	s.stopCLI()
	if _, err := os.Stat(filepath.Join(s.store.Root(), cliapi.EndpointFile)); !os.IsNotExist(err) {
		t.Fatalf("endpoint survived shutdown: %v", err)
	}
}

func TestCLIServerRejectsUnauthorizedAndBrowserRequests(t *testing.T) {
	s := &Service{}
	handler := s.cliHandler(strings.Repeat("a", 64))
	for _, test := range []struct {
		token, origin, body string
		code                int
	}{
		{"", "", `{"method":"GetBuildInfo","args":[]}`, 403},
		{"Bearer " + strings.Repeat("a", 64), "https://example.com", `{"method":"GetBuildInfo","args":[]}`, 403},
		{"Bearer " + strings.Repeat("a", 64), "", `{"method":"GetBuildInfo","args":[]} {}`, 400},
		{"Bearer " + strings.Repeat("a", 64), "", `{"method":"GetBuildInfo","args":[1]}`, 400},
		{"Bearer " + strings.Repeat("a", 64), "", `{"method":"GetBuildInfo","args":[]}`, 200},
	} {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/v1/call", bytes.NewBufferString(test.body))
		r.Header.Set("Authorization", test.token)
		r.Header.Set("Origin", test.origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != test.code {
			t.Fatalf("got %d want %d: %s", w.Code, test.code, w.Body.String())
		}
	}
}
