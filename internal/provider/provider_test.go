package provider

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// testProviderFactories is used by every test in this package.
var testProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"vpsgb": providerserver.NewProtocol6WithError(New("test")()),
}

// testAccPreCheck guards acceptance tests (TF_ACC=1). They run against a test
// instance of the API. VPSGB_ENDPOINT and VPSGB_TOKEN must
// point at it; never at production from a test.
func testAccPreCheck(t *testing.T) {
	t.Helper()
	ep := os.Getenv("VPSGB_ENDPOINT")
	if ep == "" || os.Getenv("VPSGB_TOKEN") == "" {
		t.Fatal("VPSGB_ENDPOINT and VPSGB_TOKEN must be set for acceptance tests")
	}
	if strings.Contains(ep, "vpsgb.co.uk") && os.Getenv("VPSGB_ACC_ALLOW_PRODUCTION") != "1" {
		t.Fatal("refusing to run acceptance tests against production; point VPSGB_ENDPOINT at a test instance")
	}
}

// fakeAPI is an httptest server answering "METHOD /path" keys with canned
// handlers, for unit tests (resource.UnitTest) that need no real API. Unknown
// routes fail the test loudly instead of returning something plausible.
func fakeAPI(t *testing.T, routes map[string]http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v1")
		if h, ok := routes[key]; ok {
			w.Header().Set("Content-Type", "application/json")
			h(w, r)
			return
		}
		t.Errorf("fakeAPI: unexpected request %s %s", r.Method, r.URL.String())
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"no such route in fakeAPI","details":null,"request_id":"t"}}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// jsonBody returns a handler writing a fixed body with a status.
func jsonBody(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

// tokenOK is the GET /token answer Configure checks at startup.
var tokenOK = jsonBody(200, `{"data":{"id":"abcdefghijklmnop","name":"test","scopes":["servers:read"],"created_at":"2026-10-16T08:00:00Z","expires_at":"2026-10-23T08:00:00Z","last_used_at":null}}`)

// providerBlock renders a provider block pointing at a fake or local API.
func providerBlock(endpoint, token string) string {
	return `
provider "vpsgb" {
  endpoint = "` + endpoint + `/api/v1"
  token    = "` + token + `"
}
`
}

func TestProviderRejectsABadTokenAtConfigure(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":   jsonBody(401, `{"error":{"code":"unauthorized","message":"The token is missing, malformed, unknown, expired or revoked.","details":null,"request_id":"r"}}`),
		"GET /regions": jsonBody(200, `{"data":[],"meta":{"pagination":{"next_cursor":null,"total":0}}}`),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, "vgb_abcdefghijklmnop_"+strings.Repeat("A", 43)) + `data "vpsgb_regions" "all" {}`,
			ExpectError: regexp.MustCompile(`VPS GB rejected the token`),
		}},
	})
}
