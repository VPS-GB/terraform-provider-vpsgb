package provider

import (
	"net/http"
	"os"
	"testing"
)

// The JSON in testdata/webcerts was captured from a test instance of the
// API, not written by hand.
func capturedWebcerts(t *testing.T, name string) http.HandlerFunc {
	t.Helper()
	b, err := os.ReadFile("testdata/webcerts/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return jsonBody(200, string(b))
}

func capturedStatus(t *testing.T, status int, name string) http.HandlerFunc {
	t.Helper()
	b, err := os.ReadFile("testdata/webcerts/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return jsonBody(status, string(b))
}

// accEnv returns an env var an acceptance test needs, or skips.
func accEnv(t *testing.T, name string) string {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		t.Skip(name + " not set")
	}
	return v
}
