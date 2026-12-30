package provider

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// fixture returns a handler serving a JSON body captured from a test
// instance of the API, from testdata/.
func fixture(t *testing.T, name string) http.HandlerFunc {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return jsonBody(200, string(b))
}

const unitToken = "vgb_abcdefghijklmnop_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
