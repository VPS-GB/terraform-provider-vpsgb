package provider

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// The JSON in testdata/servers was captured from a test instance of the API, not
// written by hand.
func capturedServers(t *testing.T, name string) http.HandlerFunc {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "servers", name+".json"))
	if err != nil {
		t.Fatalf("testdata: %v", err)
	}
	return jsonBody(200, string(b))
}

// accChain finds the fixture server by its group, for acceptance tests
// that cannot know the references in advance: the active server with
// a snapshot, a per-server firewall and group=web. Not "the first active one": a combined run has
// more than one, and the API lists them oldest first.
const accChain = `
data "vpsgb_servers" "active" {
  status = "active"
  group  = "web"
}
locals { server_id = data.vpsgb_servers.active.servers[0].id }
`
