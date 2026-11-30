package desktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"racomi/internal/cli"
	"racomi/internal/cliapi"
)

type cliServer struct {
	server   *http.Server
	endpoint cliapi.Endpoint
	path     string
	cancel   context.CancelFunc
}

func (s *Service) startCLI(ctx context.Context) error {
	if s.cli != nil || s.store == nil {
		return nil
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	token := make([]byte, 32)
	if _, err = rand.Read(token); err != nil {
		listener.Close()
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	c := &cliServer{endpoint: cliapi.Endpoint{Protocol: cliapi.Protocol, Address: listener.Addr().String(), Token: hex.EncodeToString(token)}, path: filepath.Join(s.store.Root(), cliapi.EndpointFile), cancel: cancel}
	c.server = &http.Server{Handler: s.cliHandler(c.endpoint.Token), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192, BaseContext: func(net.Listener) context.Context { return ctx }}
	data, err := json.Marshal(c.endpoint)
	if err == nil {
		var file *os.File
		file, err = os.CreateTemp(s.store.Root(), ".cli-endpoint-*")
		if err == nil {
			name := file.Name()
			defer os.Remove(name)
			_, err = file.Write(data)
			closeErr := file.Close()
			if err == nil {
				err = closeErr
			}
			if err == nil {
				err = os.Rename(name, c.path)
			}
		}
	}
	if err != nil {
		listener.Close()
		cancel()
		return err
	}
	s.cli = c
	go func() {
		if err := c.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("CLI service: %v", err)
		}
	}()
	return nil
}

func (s *Service) stopCLI() {
	c := s.cli
	if c == nil {
		return
	}
	c.cancel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.server.Shutdown(ctx); err != nil {
		_ = c.server.Close()
	}
	// A second instance may have published a new endpoint during shutdown.
	if data, err := os.ReadFile(c.path); err == nil {
		var endpoint cliapi.Endpoint
		if json.Unmarshal(data, &endpoint) == nil && endpoint.Token == c.endpoint.Token {
			_ = os.Remove(c.path)
		}
	}
	s.cli = nil
}

func (s *Service) cliHandler(token string) http.Handler {
	allowed := map[string]bool{}
	for _, command := range cli.Commands {
		if command.Method != "" {
			allowed[command.Method] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		fail := func(code int, message string) {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(cliapi.Response{Error: message})
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/call" {
			fail(http.StatusNotFound, "unknown CLI endpoint")
			return
		}
		// Browsers cannot use this API, even if a website discovers its port.
		if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			fail(http.StatusForbidden, "CLI authorization failed")
			return
		}
		var request cliapi.Request
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, cliapi.MaxRequestBytes))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			fail(http.StatusBadRequest, "invalid CLI request")
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			fail(http.StatusBadRequest, "expected a single CLI request")
			return
		}
		if !allowed[request.Method] {
			fail(http.StatusBadRequest, "method is not exposed by the CLI")
			return
		}
		// Some network/batch operations persist status before returning an error.
		// Notify on either outcome so the desktop does not retain stale records.
		if s.app != nil && cliMutates(request.Method) {
			defer s.app.Event.Emit("racomi:cli-changed")
		}
		result, err := invokeCLI(r.Context(), s, request)
		if err != nil {
			fail(http.StatusBadRequest, err.Error())
			return
		}
		data, err := json.Marshal(result)
		if err != nil {
			fail(http.StatusInternalServerError, "cannot encode CLI result")
			return
		}
		_ = json.NewEncoder(w).Encode(cliapi.Response{Result: data})
	})
}

func cliMutates(method string) bool {
	if method == "CheckUpdates" {
		return true
	} // refreshes persisted source catalogs
	for _, prefix := range []string{"Get", "Read", "List", "Search", "Preview", "Plan", "Check", "Test", "Default", "Export"} {
		if len(method) >= len(prefix) && method[:len(prefix)] == prefix {
			return false
		}
	}
	return true
}

// Reflection is limited to the audited command table, never arbitrary service
// methods. Strict decoding retains the same typed validation as Wails calls.
func invokeCLI(ctx context.Context, service any, request cliapi.Request) (result any, err error) {
	defer func() {
		if recover() != nil {
			result = nil
			err = errors.New("CLI operation failed unexpectedly; inspect state before retrying")
		}
	}()
	method := reflect.ValueOf(service).MethodByName(request.Method)
	if !method.IsValid() {
		return nil, fmt.Errorf("CLI method %s is unavailable in this application version", request.Method)
	}
	kind := method.Type()
	values := []reflect.Value{}
	offset := 0
	if kind.NumIn() > 0 && kind.In(0) == reflect.TypeFor[context.Context]() {
		values = append(values, reflect.ValueOf(ctx))
		offset = 1
	}
	if len(request.Args) != kind.NumIn()-offset {
		return nil, fmt.Errorf("%s expects %d arguments", request.Method, kind.NumIn()-offset)
	}
	for i, raw := range request.Args {
		typ := kind.In(i + offset)
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) && typ.Kind() != reflect.Pointer && typ.Kind() != reflect.Slice && typ.Kind() != reflect.Map {
			return nil, fmt.Errorf("argument %d must not be null", i+1)
		}
		value := reflect.New(typ)
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(value.Interface()); err != nil {
			return nil, fmt.Errorf("invalid argument %d: %w", i+1, err)
		}
		values = append(values, value.Elem())
	}
	outputs := method.Call(values)
	for _, value := range outputs {
		if value.Type().Implements(reflect.TypeFor[error]()) {
			if !value.IsNil() {
				return nil, value.Interface().(error)
			}
		} else {
			result = value.Interface()
		}
	}
	return result, nil
}
