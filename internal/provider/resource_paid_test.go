package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The paid resources against fakeAPI, with JSON captured from a test
// instance (testdata/paid/). Each test names the money-safety
// property it proves.

func paidFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/paid/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// withStatus rewrites one captured body's data.status (the same document at a
// later moment of its own lifecycle).
func withStatus(t *testing.T, body, status string) string {
	var doc map[string]map[string]any
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	doc["data"]["status"] = status
	b, _ := json.Marshal(doc)
	return string(b)
}

// withRecurring rewrites a captured quote's price (the catalogue changed).
func withRecurring(t *testing.T, body, amount string) string {
	return strings.ReplaceAll(body, `"amount":"12.50"`, `"amount":"`+amount+`"`)
}

const serverConfig = `
resource "vpsgb_server" "web" {
  name             = "it-web"
  plan             = %q
  image            = "debian-12"
  ssh_public_key   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl it@example"
  client_reference = "it-48c340-server"
  tags             = { env = "it" }
  group            = "it-group"
}
`

const serverRemoved = `
removed {
  from = vpsgb_server.web
  lifecycle { destroy = false }
}
`

type orderRecorder struct {
	mu     sync.Mutex
	posts  int
	keys   []string
	bodies []map[string]any
}

func (o *orderRecorder) record(r *http.Request) map[string]any {
	o.mu.Lock()
	defer o.mu.Unlock()
	var b map[string]any
	_ = json.NewDecoder(r.Body).Decode(&b)
	o.posts++
	o.keys = append(o.keys, r.Header.Get("Idempotency-Key"))
	o.bodies = append(o.bodies, b)
	return b
}

func fmtS(format string, a ...any) string { return fmt.Sprintf(format, a...) }

// TestPaidServerPriceInPlanCreateImmutableDestroy proves: the plan shows the
// price (from POST /quotes); the create sends exactly that price as accept,
// with an Idempotency-Key; changing a paid input is a plan-time error, not a
// replacement; a destroy plan is refused before anything is touched; and a
// removed {} block is the way to stop managing it. One order in all.
func TestPaidServerPriceInPlanCreateImmutableDestroy(t *testing.T) {
	rec := &orderRecorder{}
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":   tokenOK,
		"POST /quotes": jsonBody(200, paidFixture(t, "quote-server")),
		"POST /servers": func(w http.ResponseWriter, r *http.Request) {
			b := rec.record(r)
			acc, _ := b["accept"].(map[string]any)
			if r.Header.Get("Idempotency-Key") == "" || acc["due_now"] != "0.00" || acc["recurring"] != "12.50" ||
				acc["currency"] != "GBP" || acc["period"] != "month" || b["plan"] != "AG-2.8" || b["image"] != "debian-12" {
				t.Errorf("create body not the planned price/inputs: key %q body %v", r.Header.Get("Idempotency-Key"), b)
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(paidFixture(t, "create-server")))
		},
		"GET /servers/VPSGB-VPS-H4RK464E": jsonBody(200, paidFixture(t, "get-server")),
	})
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg + fmtS(serverConfig, "AG-2.8"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectKnownValue("vpsgb_server.web", tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact("12.50")),
					plancheck.ExpectKnownValue("vpsgb_server.web", tfjsonpath.New("price").AtMapKey("due_now"), knownvalue.StringExact("0.00")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("vpsgb_server.web", tfjsonpath.New("id"), knownvalue.StringExact("VPSGB-VPS-H4RK464E")),
					statecheck.ExpectKnownValue("vpsgb_server.web", tfjsonpath.New("status"), knownvalue.StringExact("pending")),
					statecheck.ExpectKnownValue("vpsgb_server.web", tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact("12.50")),
					statecheck.ExpectKnownValue("vpsgb_server.web", tfjsonpath.New("storage"), knownvalue.StringExact("none")),
					statecheck.ExpectKnownValue("vpsgb_server.web", tfjsonpath.New("on_destroy"), knownvalue.StringExact("error")),
				},
			},
			{
				// A paid input changed: refused at PLAN, never a replacement (which would buy a second server).
				Config:      cfg + fmtS(serverConfig, "AG-4.16"),
				ExpectError: regexp.MustCompile(`plan cannot be changed on an existing server`),
			},
			{
				// Removed from configuration: the destroy plan fails before anything is touched.
				Config:      cfg,
				ExpectError: regexp.MustCompile(`This server cannot be destroyed this way`),
			},
			{
				// The explicit way to stop managing it: removed {}, which never cancels.
				Config: cfg + serverRemoved,
			},
		},
	})
	if rec.posts != 1 {
		t.Fatalf("orders placed: %d, want exactly 1", rec.posts)
	}
}

// TestPaidServerPriceChangedBetweenPlanAndApply proves the catalogue moving
// between the plan and the apply never orders at the new price: the apply
// fails, and no create is ever sent.
func TestPaidServerPriceChangedBetweenPlanAndApply(t *testing.T) {
	var quotes atomic.Int32
	rec := &orderRecorder{}
	quote := paidFixture(t, "quote-server")
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"POST /quotes": func(w http.ResponseWriter, _ *http.Request) {
			body := quote
			if quotes.Add(1) > 1 {
				body = withRecurring(t, quote, "13.50")
			}
			_, _ = w.Write([]byte(body))
		},
		"POST /servers": func(w http.ResponseWriter, r *http.Request) { rec.record(r); w.WriteHeader(500) },
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, testToken) + fmtS(serverConfig, "AG-2.8"),
			ExpectError: regexp.MustCompile(`(?s)inconsistent final plan|price changed`),
		}},
	})
	if rec.posts != 0 {
		t.Fatalf("a create was sent after the price moved: %d", rec.posts)
	}
}

// TestPaidServerPriceChangedAtCreate proves the API's own lock: if the price
// moves after the last plan, the create's 409 price_changed is reported as
// "nothing was ordered", and nothing reaches the state.
func TestPaidServerPriceChangedAtCreate(t *testing.T) {
	rec := &orderRecorder{}
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":   tokenOK,
		"POST /quotes": jsonBody(200, paidFixture(t, "quote-server")),
		"POST /servers": func(w http.ResponseWriter, r *http.Request) {
			rec.record(r)
			w.WriteHeader(409)
			_, _ = w.Write([]byte(paidFixture(t, "price-changed-server")))
		},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, testToken) + fmtS(serverConfig, "AG-2.8"),
			ExpectError: regexp.MustCompile(`The price changed: nothing was ordered`),
		}},
	})
	if rec.posts != 1 {
		t.Fatalf("creates sent: %d, want 1 (a 409 is not retried)", rec.posts)
	}
}

// TestPaidServerReplayAfterDroppedConnection proves a create whose response
// is lost is retried with the SAME Idempotency-Key -- the API then replays the
// one order instead of placing a second.
func TestPaidServerReplayAfterDroppedConnection(t *testing.T) {
	rec := &orderRecorder{}
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":   tokenOK,
		"POST /quotes": jsonBody(200, paidFixture(t, "quote-server")),
		"POST /servers": func(w http.ResponseWriter, r *http.Request) {
			rec.record(r)
			if rec.posts == 1 { // the order was placed; the answer never arrives
				hj, ok := w.(http.Hijacker)
				if !ok {
					t.Fatal("no hijacker")
				}
				c, _, _ := hj.Hijack()
				_ = c.Close()
				return
			}
			w.Header().Set("Idempotent-Replayed", "true")
			w.WriteHeader(201)
			_, _ = w.Write([]byte(paidFixture(t, "create-server")))
		},
		"GET /servers/VPSGB-VPS-H4RK464E": jsonBody(200, paidFixture(t, "get-server")),
	})
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + fmtS(serverConfig, "AG-2.8"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("vpsgb_server.web", tfjsonpath.New("id"), knownvalue.StringExact("VPSGB-VPS-H4RK464E")),
				}},
			{Config: cfg + serverRemoved},
		},
	})
	if rec.posts != 2 || rec.keys[0] == "" || rec.keys[0] != rec.keys[1] {
		t.Fatalf("want two attempts under one key, got %d attempts, keys %q", rec.posts, rec.keys)
	}
}

const unknownPlanConfig = `
resource "terraform_data" "plan" { input = "AG-2.8" }
resource "vpsgb_server" "web" {
  name             = "it-web"
  plan             = terraform_data.plan.output
  image            = "debian-12"
  ssh_public_key   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl it@example"
  client_reference = "it-48c340-server"
  tags             = { env = "it" }
  group            = "it-group"
  %s
}
`

// TestPaidUnknownPriceNeedsCeiling proves a price nobody could see is never
// accepted: with a price-affecting input unknown at plan, the plan fails
// without max_monthly_price; with a ceiling below the price, nothing is
// ordered; with one above it, the order is placed at the apply-time quote.
func TestPaidUnknownPriceNeedsCeiling(t *testing.T) {
	rec := &orderRecorder{}
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":   tokenOK,
		"POST /quotes": jsonBody(200, paidFixture(t, "quote-server")),
		"POST /servers": func(w http.ResponseWriter, r *http.Request) {
			b := rec.record(r)
			if acc, _ := b["accept"].(map[string]any); acc["recurring"] != "12.50" {
				t.Errorf("accept %v", b["accept"])
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(paidFixture(t, "create-server")))
		},
		"GET /servers/VPSGB-VPS-H4RK464E": jsonBody(200, paidFixture(t, "get-server")),
	})
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + fmtS(unknownPlanConfig, ""), ExpectError: regexp.MustCompile(`The price of this server cannot be shown`)},
			{Config: cfg + fmtS(unknownPlanConfig, `max_monthly_price = "10.00"`), ExpectError: regexp.MustCompile(`max_monthly_price`)},
			{Config: cfg + fmtS(unknownPlanConfig, `max_monthly_price = "20.00"`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("vpsgb_server.web", tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact("12.50")),
				}},
			{Config: cfg + `resource "terraform_data" "plan" { input = "AG-2.8" }` + serverRemoved},
		},
	})
	if rec.posts != 1 {
		t.Fatalf("orders placed: %d, want 1 (only within the ceiling)", rec.posts)
	}
}

// TestPaidLoadBalancerAndObjectStorageImport proves the other two products
// share the machinery: create at the planned price, import by id with every
// attribute read back, destroy refused.
func TestPaidLoadBalancerAndObjectStorageImport(t *testing.T) {
	rec := &orderRecorder{}
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"POST /quotes": func(w http.ResponseWriter, r *http.Request) {
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			_, _ = w.Write([]byte(paidFixture(t, "quote-"+b["type"].(string))))
		},
		"POST /load-balancers": func(w http.ResponseWriter, r *http.Request) {
			if acc, _ := rec.record(r)["accept"].(map[string]any); acc["due_now"] != "6.00" || acc["recurring"] != "6.00" {
				t.Errorf("lb accept %v", acc)
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(paidFixture(t, "create-load_balancer")))
		},
		"POST /object-storage": func(w http.ResponseWriter, r *http.Request) {
			if acc, _ := rec.record(r)["accept"].(map[string]any); acc["due_now"] != "1.50" || acc["recurring"] != "1.50" {
				t.Errorf("os accept %v", acc)
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(paidFixture(t, "create-object_storage")))
		},
		"GET /load-balancers/VPSGB-LBR-LY9RN7Q3": jsonBody(200, paidFixture(t, "get-load_balancer")),
		"GET /object-storage/VPSGB-OBJ-L7KF6VCH": jsonBody(200, paidFixture(t, "get-object_storage")),
	})
	cfg := providerBlock(srv.URL, testToken) + `
resource "vpsgb_load_balancer" "lb" {
  name             = "it-lb"
  plan             = "lb-standard"
  client_reference = "it-48c340-load_balancer"
}
resource "vpsgb_object_storage" "os" {
  name             = "it-os"
  plan             = "obj-50"
  client_reference = "it-48c340-object_storage"
}
`
	removed := `
removed {
  from = vpsgb_load_balancer.lb
  lifecycle { destroy = false }
}
removed {
  from = vpsgb_object_storage.os
  lifecycle { destroy = false }
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg, ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("vpsgb_load_balancer.lb", tfjsonpath.New("price").AtMapKey("due_now"), knownvalue.StringExact("6.00")),
				statecheck.ExpectKnownValue("vpsgb_load_balancer.lb", tfjsonpath.New("status"), knownvalue.StringExact("awaiting_customer")),
				statecheck.ExpectKnownValue("vpsgb_object_storage.os", tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact("1.50")),
			}},
			{ResourceName: "vpsgb_load_balancer.lb", ImportState: true, ImportStateId: "VPSGB-LBR-LY9RN7Q3", ImportStateVerify: true, Config: cfg},
			{ResourceName: "vpsgb_object_storage.os", ImportState: true, ImportStateId: "VPSGB-OBJ-L7KF6VCH", ImportStateVerify: true, Config: cfg},
			{Config: providerBlock(srv.URL, testToken), ExpectError: regexp.MustCompile(`cannot be destroyed this way`)},
			{Config: providerBlock(srv.URL, testToken) + removed},
		},
	})
	if rec.posts != 2 {
		t.Fatalf("orders placed: %d, want 2", rec.posts)
	}
}

// TestPaidOrderReadyWaits proves the free waiter blocks until the order is
// active (and only then), polling the generic resource read.
func TestPaidOrderReadyWaits(t *testing.T) {
	var reads atomic.Int32
	active := paidFixture(t, "resource-server-active")
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /resources/VPSGB-VPS-AGYV6PP8": func(w http.ResponseWriter, _ *http.Request) {
			body := active
			if reads.Add(1) < 3 {
				body = withStatus(t, active, "provisioning")
			}
			_, _ = w.Write([]byte(body))
		},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
provider "vpsgb" {
  endpoint      = "` + srv.URL + `/api/v1"
  token         = "` + testToken + `"
  poll_interval = "10ms"
}
resource "vpsgb_order_ready" "web" { id = "VPSGB-VPS-AGYV6PP8" }
`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("vpsgb_order_ready.web", tfjsonpath.New("status"), knownvalue.StringExact("active")),
			},
		}},
	})
	if reads.Load() < 3 {
		t.Fatalf("returned before the order was active (%d reads)", reads.Load())
	}
}
