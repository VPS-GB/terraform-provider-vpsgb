package provider

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Unit tests for the game-server and managed-service data sources. Every body
// in testdata/gamems was captured from a test instance of the API, not written
// by hand.

const gmsToken = "vgb_abcdefghijklmnop_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func gmsCaptured(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "gamems", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGameServerDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                          tokenOK,
		"GET /game-servers/VPSGB-GH-2R9KFCTR": jsonBody(200, gmsCaptured(t, "game_server_active")),
		"GET /game-servers/VPSGB-GH-5S72JXX6": jsonBody(200, gmsCaptured(t, "game_server_unpaid")),
	})
	ds := "data.vpsgb_game_server.a"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, gmsToken) + `
data "vpsgb_game_server" "a" { id = "VPSGB-GH-2R9KFCTR" }
data "vpsgb_game_server" "u" { id = "VPSGB-GH-5S72JXX6" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("status"), knownvalue.StringExact("active")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("region"), knownvalue.StringExact("lon1")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("memory_mb"), knownvalue.Int64Exact(2048)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"amount": knownvalue.StringExact("6.00"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.StringExact("month")})),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("price").AtMapKey("due_now").AtMapKey("period"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("payment").AtMapKey("status"), knownvalue.StringExact("paid")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("required_action"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("cancellation").AtMapKey("self_service"), knownvalue.Bool(false)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("group"), knownvalue.StringExact("production")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("tags"), knownvalue.MapExact(map[string]knownvalue.Check{"env": knownvalue.StringExact("live")})),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("created_at"), knownvalue.StringRegexp(regexp.MustCompile(`^2026-10-16T\d\d:\d\d:\d\dZ$`))),
				statecheck.ExpectKnownValue("data.vpsgb_game_server.u", tfjsonpath.New("status"), knownvalue.StringExact("awaiting_customer")),
				statecheck.ExpectKnownValue("data.vpsgb_game_server.u", tfjsonpath.New("required_action").AtMapKey("url"),
					knownvalue.StringExact("https://www.vpsgb.co.uk/pay?product=game&ref=VPSGB-GH-5S72JXX6")),
				statecheck.ExpectKnownValue("data.vpsgb_game_server.u", tfjsonpath.New("activated_at"), knownvalue.Null()),
			},
		}},
	})
}

func TestGameServerDataSource_notFound(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                          tokenOK,
		"GET /game-servers/VPSGB-GH-NOPE2222": jsonBody(404, `{"error":{"code":"not_found","message":"There is no such game server.","details":null,"request_id":"r"}}`),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, gmsToken) + `data "vpsgb_game_server" "x" { id = "VPSGB-GH-NOPE2222" }`,
			ExpectError: regexp.MustCompile(`There is no such game server`),
		}},
	})
}

func TestGameServersDataSource_unit(t *testing.T) {
	list := gmsCaptured(t, "game_servers_list")
	// Two pages from the captured items, to prove the cursor is followed.
	parts := strings.SplitN(list, `},{"id":"VPSGB-GH-5S72JXX6"`, 2)
	page1 := parts[0] + `}],"meta":{"pagination":{"next_cursor":"CUR1","total":2}}}`
	page2 := `{"data":[{"id":"VPSGB-GH-5S72JXX6"` + parts[1]
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /game-servers": func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("group") != "production" || strings.Join(q["tag"], ",") != "env:live,team:ops" {
				t.Errorf("filters not sent as the API takes them: %s", r.URL.RawQuery)
			}
			if q.Get("cursor") == "CUR1" {
				_, _ = w.Write([]byte(page2))
				return
			}
			_, _ = w.Write([]byte(page1))
		},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, gmsToken) + `
data "vpsgb_game_servers" "all" {
  group = "production"
  tags  = { env = "live", team = "ops" }
}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_game_servers.all", tfjsonpath.New("game_servers"), knownvalue.ListSizeExact(2)),
				statecheck.ExpectKnownValue("data.vpsgb_game_servers.all", tfjsonpath.New("game_servers").AtSliceIndex(1).AtMapKey("id"),
					knownvalue.StringExact("VPSGB-GH-5S72JXX6")),
			},
		}},
	})
}

func TestGameServerStatusDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /game-servers/VPSGB-GH-2R9KFCTR/status": jsonBody(200, gmsCaptured(t, "game_server_status")),
		"GET /game-servers/VPSGB-GH-DOWN2222/status": jsonBody(200, gmsCaptured(t, "game_server_status_unknown")),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, gmsToken) + `
data "vpsgb_game_server_status" "a" { id = "VPSGB-GH-2R9KFCTR" }
data "vpsgb_game_server_status" "d" { id = "VPSGB-GH-DOWN2222" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_game_server_status.a", tfjsonpath.New("state"), knownvalue.StringExact("running")),
				statecheck.ExpectKnownValue("data.vpsgb_game_server_status.a", tfjsonpath.New("players_online"), knownvalue.Int64Exact(2)),
				statecheck.ExpectKnownValue("data.vpsgb_game_server_status.a", tfjsonpath.New("metrics").AtMapKey("cpu_percent"), knownvalue.Float64Exact(7)),
				statecheck.ExpectKnownValue("data.vpsgb_game_server_status.a", tfjsonpath.New("metrics").AtMapKey("tps"), knownvalue.Null()),
				// The panel being down is a state, not an error.
				statecheck.ExpectKnownValue("data.vpsgb_game_server_status.d", tfjsonpath.New("state"), knownvalue.StringExact("unknown")),
				statecheck.ExpectKnownValue("data.vpsgb_game_server_status.d", tfjsonpath.New("checked_at"), knownvalue.Null()),
			},
		}},
	})
}

func TestGameServerSchedulesDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /game-servers/VPSGB-GH-2R9KFCTR/schedules": jsonBody(200, gmsCaptured(t, "game_server_schedules")),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, gmsToken) + `data "vpsgb_game_server_schedules" "s" { game_server_id = "VPSGB-GH-2R9KFCTR" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_game_server_schedules.s", tfjsonpath.New("schedules"), knownvalue.ListExact([]knownvalue.Check{
					knownvalue.ObjectPartial(map[string]knownvalue.Check{"action": knownvalue.StringExact("restart"), "frequency": knownvalue.StringExact("daily"),
						"hour_utc": knownvalue.Int64Exact(3), "enabled": knownvalue.Bool(true), "managed": knownvalue.Bool(true)}),
					knownvalue.ObjectPartial(map[string]knownvalue.Check{"action": knownvalue.StringExact("backup"), "frequency": knownvalue.StringExact("every_6h"),
						"hour_utc": knownvalue.Null()}),
					knownvalue.ObjectPartial(map[string]knownvalue.Check{"frequency": knownvalue.StringExact("hourly"), "enabled": knownvalue.Bool(false)}),
				})),
			},
		}},
	})
}

// A server that is not active yet cannot be asked: an error, never an empty list.
func TestGameServerSchedulesDataSource_wrongState(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /game-servers/VPSGB-GH-5S72JXX6/schedules": jsonBody(409, `{"error":{"code":"wrong_state","message":"This game server is not running yet, so there is nothing to read from it.","details":{"reason":"not_active","current_status":"awaiting_customer","current_state":null},"request_id":"r"}}`),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, gmsToken) + `data "vpsgb_game_server_schedules" "s" { game_server_id = "VPSGB-GH-5S72JXX6" }`,
			ExpectError: regexp.MustCompile(`not running yet`),
		}},
	})
}

func TestManagedServiceDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /managed-services/VPSGB-MS-KWDJH7NW": jsonBody(200, gmsCaptured(t, "managed_service_pending_change")),
		"GET /managed-services/VPSGB-MS-NSRDLJBE": jsonBody(200, gmsCaptured(t, "managed_service_cancelling")),
		"GET /managed-services/VPSGB-MS-B7YCHKQL": jsonBody(200, gmsCaptured(t, "managed_service_consent")),
	})
	m, c, e := "data.vpsgb_managed_service.mon", "data.vpsgb_managed_service.bak", "data.vpsgb_managed_service.edr"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, gmsToken) + `
data "vpsgb_managed_service" "mon" { id = "VPSGB-MS-KWDJH7NW" }
data "vpsgb_managed_service" "bak" { id = "VPSGB-MS-NSRDLJBE" }
data "vpsgb_managed_service" "edr" { id = "VPSGB-MS-B7YCHKQL" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(m, tfjsonpath.New("plan"), knownvalue.StringExact("monitoring")),
				statecheck.ExpectKnownValue(m, tfjsonpath.New("quantity"), knownvalue.Int64Exact(5)),
				statecheck.ExpectKnownValue(m, tfjsonpath.New("pending_change").AtMapKey("quantity"), knownvalue.Int64Exact(8)),
				statecheck.ExpectKnownValue(m, tfjsonpath.New("pending_change").AtMapKey("price").AtMapKey("amount"), knownvalue.StringExact("68.00")),
				statecheck.ExpectKnownValue(m, tfjsonpath.New("usage").AtMapKey("units_in_use"), knownvalue.Null()),
				statecheck.ExpectKnownValue(m, tfjsonpath.New("cancellation").AtMapKey("billing_stopped"), knownvalue.Null()),
				statecheck.ExpectKnownValue(m, tfjsonpath.New("group"), knownvalue.StringExact("ops")),
				statecheck.ExpectKnownValue(c, tfjsonpath.New("status"), knownvalue.StringExact("cancelling")),
				statecheck.ExpectKnownValue(c, tfjsonpath.New("cancellation").AtMapKey("billing_stopped"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue(c, tfjsonpath.New("cancellation").AtMapKey("notice_days"), knownvalue.Int64Exact(30)),
				statecheck.ExpectKnownValue(c, tfjsonpath.New("cancellation").AtMapKey("purge_at"), knownvalue.NotNull()),
				statecheck.ExpectKnownValue(c, tfjsonpath.New("price").AtMapKey("unit_price").AtMapKey("amount"), knownvalue.StringExact("12.00")),
				statecheck.ExpectKnownValue(c, tfjsonpath.New("options"), knownvalue.MapExact(map[string]knownvalue.Check{
					"storage": knownvalue.StringExact("extra1tb"), "support": knownvalue.StringExact("standard")})),
				statecheck.ExpectKnownValue(e, tfjsonpath.New("status_reason"), knownvalue.StringExact("consent")),
				statecheck.ExpectKnownValue(e, tfjsonpath.New("required_action").AtMapKey("type"), knownvalue.StringExact("consent")),
				statecheck.ExpectKnownValue(e, tfjsonpath.New("pending_change"), knownvalue.Null()),
				statecheck.ExpectKnownValue(e, tfjsonpath.New("console_url"), knownvalue.Null()),
			},
		}},
	})
}

func TestManagedServicesDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /managed-services": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("plan") != "monitoring" || r.URL.Query().Get("status") != "active" {
				t.Errorf("filters not sent: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(gmsCaptured(t, "managed_services_list")))
		},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, gmsToken) + `
data "vpsgb_managed_services" "m" {
  plan   = "monitoring"
  status = "active"
}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_managed_services.m", tfjsonpath.New("managed_services"), knownvalue.ListSizeExact(3)),
				statecheck.ExpectKnownValue("data.vpsgb_managed_services.m", tfjsonpath.New("managed_services").AtSliceIndex(2).AtMapKey("plan"),
					knownvalue.StringExact("backup-servers")),
			},
		}},
	})
}

// Acceptance: against a test instance, with VPSGB_TOKEN set to the test
// account's token.
func TestAccGameServerDataSources(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
data "vpsgb_game_servers" "active" { status = "active" }
data "vpsgb_game_server" "one" { id = data.vpsgb_game_servers.active.game_servers[0].id }
data "vpsgb_game_server_status" "one" { id = data.vpsgb_game_server.one.id }
data "vpsgb_game_server_schedules" "one" { game_server_id = data.vpsgb_game_server.one.id }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_game_servers.active", tfjsonpath.New("game_servers"), knownvalue.ListSizeExact(1)),
				statecheck.ExpectKnownValue("data.vpsgb_game_server.one", tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^VPSGB-GH-`))),
				statecheck.ExpectKnownValue("data.vpsgb_game_server.one", tfjsonpath.New("region"), knownvalue.StringExact("lon1")),
				statecheck.ExpectKnownValue("data.vpsgb_game_server.one", tfjsonpath.New("group"), knownvalue.StringExact("production")),
				statecheck.ExpectKnownValue("data.vpsgb_game_server_status.one", tfjsonpath.New("state"), knownvalue.StringExact("running")),
				statecheck.ExpectKnownValue("data.vpsgb_game_server_schedules.one", tfjsonpath.New("schedules").AtSliceIndex(0), knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"action": knownvalue.StringExact("restart"), "frequency": knownvalue.StringExact("daily"), "hour_utc": knownvalue.Int64Exact(3)})),
			},
		}, {
			// Another customer's id, or one that does not exist, is a 404.
			Config:      `data "vpsgb_game_server" "x" { id = "VPSGB-GH-ZZZZZZZZ" }`,
			ExpectError: regexp.MustCompile(`no such game server`),
		}},
	})
}

func TestAccManagedServiceDataSources(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
data "vpsgb_managed_services" "all" {}
data "vpsgb_managed_services" "cancelling" { status = "cancelling" }
data "vpsgb_managed_services" "monitoring" { plan = "monitoring" }
data "vpsgb_managed_service" "mon" { id = data.vpsgb_managed_services.monitoring.managed_services[0].id }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_managed_services.all", tfjsonpath.New("managed_services"), knownvalue.ListSizeExact(3)),
				statecheck.ExpectKnownValue("data.vpsgb_managed_services.cancelling", tfjsonpath.New("managed_services").AtSliceIndex(0).AtMapKey("plan"),
					knownvalue.StringExact("backup-servers")),
				statecheck.ExpectKnownValue("data.vpsgb_managed_service.mon", tfjsonpath.New("pending_change").AtMapKey("quantity"), knownvalue.Int64Exact(8)),
				statecheck.ExpectKnownValue("data.vpsgb_managed_service.mon", tfjsonpath.New("group"), knownvalue.StringExact("ops")),
			},
		}},
	})
}
