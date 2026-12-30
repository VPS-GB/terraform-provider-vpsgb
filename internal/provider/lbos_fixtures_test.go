package provider

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// The load balancer and object storage unit tests answer with JSON captured
// from a test instance of the API, not invented: testdata/lbos/.

const (
	fxLB         = "VPSGB-LBR-Y2QPCMHC"
	fxLBUnpaid   = "VPSGB-LBR-AM85FYLW"
	fxListener80 = "c86c9b43-8b74-4cd5-a236-64b93916535e"
	fxListener44 = "18cea362-fb5c-40d2-ab4d-ea9724f34745"
	fxServer     = "VPSGB-VPS-XMEXV5CW"
	fxOS         = "VPSGB-OBJ-RTLJMS44"
	fxToken      = "vgb_abcdefghijklmnop_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
)

// lbosFixture is one captured response body.
func lbosFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "lbos", name+".json"))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return string(b)
}

// lbosFixtureItem is item i of a captured list response, as raw JSON.
func lbosFixtureItem(t *testing.T, name string, i int) json.RawMessage {
	t.Helper()
	var env struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(lbosFixture(t, name)), &env); err != nil || i >= len(env.Data) {
		t.Fatalf("fixture %s item %d: %v", name, i, err)
	}
	return env.Data[i]
}

// pagedList answers a list route with one captured item per page, following
// ?cursor= -- the captured items in the API's own envelope, to prove the data
// sources follow next_cursor to the end.
func pagedList(t *testing.T, name string) http.HandlerFunc {
	var env struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(lbosFixture(t, name)), &env); err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		i := 0
		if c := r.URL.Query().Get("cursor"); c != "" {
			i = int(c[0] - '0')
		}
		var next any
		if i+1 < len(env.Data) {
			next = string(rune('0' + i + 1))
		}
		body, _ := json.Marshal(map[string]any{
			"data": env.Data[i : i+1],
			"meta": map[string]any{"pagination": map[string]any{"next_cursor": next, "total": len(env.Data)}},
		})
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}
}

func notFound(what string) http.HandlerFunc {
	return jsonBody(404, `{"error":{"code":"not_found","message":"There is no such `+what+`.","details":null,"request_id":"0123456789abcdef0123456789abcdef"}}`)
}
