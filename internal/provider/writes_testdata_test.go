package provider

import (
	"context"
	"time"

	"fmt"
	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"

	"encoding/json"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// The JSON in testdata/writes was captured from a test instance of the API, not
// written by hand. Stateful fakes below start from a capture and answer later
// calls in the same shape.
func capturedWrite(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "writes", name+".json"))
	if err != nil {
		t.Fatalf("testdata: %v", err)
	}
	return b
}

// capturedData returns the "data" member of a captured success envelope.
func capturedData(t *testing.T, name string) map[string]any {
	t.Helper()
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(capturedWrite(t, name), &env); err != nil {
		t.Fatalf("testdata %s: %v", name, err)
	}
	return env.Data
}

// recorder keeps the bodies a fake received, by route, for assertions.
type recorder struct {
	mu     sync.Mutex
	bodies map[string][]map[string]any
}

func newRecorder() *recorder { return &recorder{bodies: map[string][]map[string]any{}} }

func (r *recorder) take(route string, req *http.Request) map[string]any {
	var m map[string]any
	b, _ := io.ReadAll(req.Body)
	_ = json.Unmarshal(b, &m)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bodies[route] = append(r.bodies[route], m)
	return m
}

func (r *recorder) all(route string) []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]map[string]any(nil), r.bodies[route]...)
}

func writeData(w http.ResponseWriter, status int, data any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

// stateID imports by the id attribute already in state.
func stateID(res string) func(*terraform.State) (string, error) {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[res]
		if !ok {
			return "", fmt.Errorf("%s not in state", res)
		}
		return rs.Primary.Attributes["id"], nil
	}
}

// newTestServer serves a whole handler (for fakes keyed on more than method+path).
func newTestServer(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// providerBlockFast is providerBlock with a 10 ms poll_interval, for
// resources that wait (a server to be built, a snapshot to be written).
func providerBlockFast(endpoint, token string) string {
	return `
provider "vpsgb" {
  endpoint      = "` + endpoint + `/api/v1"
  token         = "` + token + `"
  poll_interval = "10ms"
}
`
}

// Retried 409s (request_in_progress, firewall_busy) cost no real time in tests.
func init() {
	testClientOptions = []client.Option{client.WithSleep(func(context.Context, time.Duration) error { return nil })}
}
