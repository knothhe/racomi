// Package cliapi connects the terminal client to the desktop process that owns
// the library. The terminal never opens a second writable Store.
package cliapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"racomi/internal/buildinfo"
)

const EndpointFile = "cli-endpoint.json"
const Protocol = 1
const MaxRequestBytes = 4 << 20
const MaxResponseBytes = 64 << 20

type Endpoint struct {
	Protocol int    `json:"protocol"`
	Address  string `json:"address"`
	Token    string `json:"token"`
}

type Request struct {
	Method string            `json:"method"`
	Args   []json.RawMessage `json:"args"`
}

type Response struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func DefaultRoot() (string, error) {
	if root := os.Getenv("RACOMI_DATA_DIR"); root != "" {
		return filepath.Abs(root)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, buildinfo.DataDirectoryName()), nil
}

func Call(ctx context.Context, root, method string, args []json.RawMessage) (json.RawMessage, error) {
	if root == "" {
		var err error
		root, err = DefaultRoot()
		if err != nil {
			return nil, err
		}
	}
	path := filepath.Join(root, EndpointFile)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("open racomi desktop for this data directory first (%s): %w", root, err)
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return nil, errors.New("CLI endpoint must be a private regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var endpoint Endpoint
	if err = json.Unmarshal(data, &endpoint); err != nil {
		return nil, errors.New("invalid CLI endpoint; restart racomi")
	}
	host, port, err := net.SplitHostPort(endpoint.Address)
	if err != nil || host != "127.0.0.1" || port == "" || endpoint.Protocol != Protocol || len(endpoint.Token) != 64 {
		return nil, errors.New("incompatible or invalid CLI endpoint; restart or update racomi")
	}
	body, err := json.Marshal(Request{method, args})
	if err != nil {
		return nil, err
	}
	if len(body) > MaxRequestBytes {
		return nil, errors.New("CLI request exceeds 4 MiB")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+endpoint.Address+"/v1/call", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+endpoint.Token)
	req.Header.Set("Content-Type", "application/json")
	// Never send the local token to a proxy or redirect target.
	transport := &http.Transport{DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach racomi desktop; open it for %s (an interrupted mutation may already have completed; inspect state before retrying): %w", root, err)
	}
	defer res.Body.Close()
	data, err = io.ReadAll(io.LimitReader(res.Body, MaxResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxResponseBytes {
		return nil, errors.New("CLI response exceeds 64 MiB")
	}
	var response Response
	if err = json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("invalid CLI response (HTTP %d)", res.StatusCode)
	}
	if response.Error != "" {
		return nil, errors.New(response.Error)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CLI request failed (HTTP %d)", res.StatusCode)
	}
	if len(response.Result) == 0 {
		return json.RawMessage("null"), nil
	}
	return response.Result, nil
}
