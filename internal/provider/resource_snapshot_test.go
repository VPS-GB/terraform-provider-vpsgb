package provider

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

type snapFake struct {
	mu        sync.Mutex
	created   map[string]any // the captured 202, once made
	gets      int
	deletes   int
	posts     int
	keys      []string
	busyFirst bool // the first POST meets a server busy with another snapshot
	lostID    bool // the first POST answers 504 upstream_timeout (started, id unknown)
}

func (f *snapFake) handler(t *testing.T) http.Handler {
	created := capturedData(t, "snapshot-create")
	avail := capturedData(t, "snapshot-get")
	id := created["id"].(string)
	server := created["server_id"].(string)
	busy := `{"error":{"code":"conflict","message":"The server is busy.","details":{"reason":"server_busy"},"request_id":"t"}}`
	lost := `{"error":{"code":"upstream_timeout","message":"The snapshot was started but its id is not known yet.","details":null,"request_id":"t"}}`
	nf := `{"error":{"code":"not_found","message":"There is no such snapshot.","details":null,"request_id":"t"}}`
	inProgress := `{"error":{"code":"request_in_progress","message":"A request with this Idempotency-Key is still being processed.","details":null,"request_id":"t"}}`
	ws := `{"error":{"code":"wrong_state","message":"Still being written.","details":{"current_status":"creating","current_state":null},"request_id":"t"}}`
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		p := strings.TrimPrefix(r.URL.Path, "/api/v1")
		switch {
		case p == "/token":
			tokenOK(w, r)
		case r.Method == "GET" && p == "/snapshots":
			if r.URL.Query().Get("server_id") != server {
				t.Errorf("list for %q", r.URL.Query().Get("server_id"))
			}
			items := []any{}
			if f.created != nil {
				items = append(items, f.created)
			}
			_, _ = w.Write([]byte(`{"data":` + mustJSON(items) + `,"meta":{"pagination":{"next_cursor":null,"total":` + map[bool]string{true: "1", false: "0"}[len(items) == 1] + `}}}`))
		case r.Method == "POST" && p == "/snapshots":
			f.posts++
			f.keys = append(f.keys, r.Header.Get("Idempotency-Key"))
			if f.busyFirst && f.posts == 1 {
				jsonBody(409, busy)(w, r)
				return
			}
			if f.lostID && f.posts > 1 && r.Header.Get("Idempotency-Key") == f.keys[0] {
				// The API's answer to a retry while the first attempt's key is
				// still reserved: it never finished, so it was never stored.
				jsonBody(409, inProgress)(w, r)
				return
			}
			f.created = created
			if f.lostID && f.posts == 1 {
				jsonBody(504, lost)(w, r)
				return
			}
			writeData(w, 202, created)
		case p == "/snapshots/"+id && r.Method == "GET":
			if f.created == nil {
				jsonBody(404, nf)(w, r)
				return
			}
			f.gets++
			if f.gets == 1 {
				writeData(w, 200, created)
				return
			}
			writeData(w, 200, avail)
		case p == "/snapshots/"+id && r.Method == "DELETE":
			f.deletes++
			if f.deletes == 1 {
				jsonBody(409, ws)(w, r)
				return
			}
			f.created = nil
			w.WriteHeader(204)
		default:
			t.Errorf("snapFake: unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	})
}

func snapConfig(url, server, label string) string {
	return providerBlockFast(url, testToken) + `resource "vpsgb_snapshot" "s" {
  server_id = "` + server + `"
  label     = "` + label + `"
}`
}

func TestSnapshotResource_unit(t *testing.T) {
	f := &snapFake{busyFirst: true}
	srv := newTestServer(t, f.handler(t))
	c := capturedData(t, "snapshot-create")
	res := "vpsgb_snapshot.s"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: snapConfig(srv.URL, c["server_id"].(string), "it before"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("id"), knownvalue.StringExact(c["id"].(string))),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("status"), knownvalue.StringExact("available")),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("size_bytes"), knownvalue.Int64Exact(249561088)),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("name"), knownvalue.StringRegexp(regexp.MustCompile(`^it before \d{4}-`))),
				},
			},
			{
				// A new label is a new snapshot: replaced (the old one deleted --
				// after waiting out its 409 -- and another taken).
				Config: snapConfig(srv.URL, c["server_id"].(string), "renamed"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionReplace)}},
			},
			{ResourceName: res, ImportState: true, ImportStateId: c["id"].(string), ImportStateVerify: true, ImportStateVerifyIgnore: []string{"label"}},
		},
	})
	if f.posts != 3 || f.keys[0] == "" || f.keys[0] == f.keys[1] {
		t.Errorf("want a refused POST (server busy), one more with a FRESH Idempotency-Key, and the replacement's: %d posts, keys %v", f.posts, f.keys)
	}
	if f.deletes != 3 {
		t.Errorf("the replace waits out a 409 (still being written) then deletes; the destroy deletes: want 3 DELETEs, got %d", f.deletes)
	}
}

// A create answered "started, id unknown" (504) finds the one new snapshot of
// that server instead of taking a second.
func TestSnapshotResource_lostID(t *testing.T) {
	f := &snapFake{lostID: true}
	srv := newTestServer(t, f.handler(t))
	c := capturedData(t, "snapshot-create")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: snapConfig(srv.URL, c["server_id"].(string), "it before"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("vpsgb_snapshot.s", tfjsonpath.New("id"), knownvalue.StringExact(c["id"].(string)))},
		}},
	})
	// The 504, then the client's own retries under the same key meeting
	// request_in_progress -- and never a POST with another key: one snapshot.
	for _, k := range f.keys {
		if k != f.keys[0] {
			t.Errorf("a second Idempotency-Key was used: %v", f.keys)
		}
	}
	if f.posts < 2 {
		t.Errorf("want the 504 and at least one retry under its key, got %d POSTs", f.posts)
	}
}

func TestSnapshotResource_refusedAtPlan(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK})
	for label, want := range map[string]string{" x": `write "x"`, "a  b": `write "a b"`, strings.Repeat("l", 41): `at most 40`} {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviderFactories,
			Steps:                    []resource.TestStep{{Config: snapConfig(srv.URL, "VPSGB-VPS-AAAA0001", label), ExpectError: regexp.MustCompile(regexp.QuoteMeta(want))}},
		})
	}
}

func TestAccWritesSnapshot(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	cfg := func(label string) string {
		return accChain + `resource "vpsgb_snapshot" "acc" {
  server_id = local.server_id
  label     = "` + label + `"
}`
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg("tf acc"), ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("vpsgb_snapshot.acc", tfjsonpath.New("status"), knownvalue.StringExact("available"))}},
			{Config: cfg("tf acc 2"), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction("vpsgb_snapshot.acc", plancheck.ResourceActionReplace)}}},
			{ResourceName: "vpsgb_snapshot.acc", ImportState: true, ImportStateIdFunc: stateID("vpsgb_snapshot.acc"),
				ImportStateVerify: true, ImportStateVerifyIgnore: []string{"label"}},
		},
	})
}
