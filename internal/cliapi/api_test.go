package cliapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCallValidatesEndpointAndDoesNotFollowRedirects(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, EndpointFile)
	write := func(address string) {
		t.Helper()
		b, _ := json.Marshal(Endpoint{Protocol, address, strings.Repeat("a", 64)})
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("example.com:80")
	if _, err := Call(context.Background(), root, "GetState", nil); err == nil {
		t.Fatal("remote endpoint accepted")
	}
	targetCalled := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targetCalled = true }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	write(strings.TrimPrefix(redirect.URL, "http://"))
	if _, err := Call(context.Background(), root, "GetState", nil); err == nil {
		t.Fatal("redirect accepted")
	}
	if targetCalled {
		t.Fatal("sent token to redirect target")
	}
}
