package provider

import (
	"encoding/json"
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

// vpsgb_managed_service, vpsgb_certificate and vpsgb_game_server against
// fakeAPI, with JSON captured from a test instance (testdata/paid2/). The
// ids and client references are read from the captures, so a fresh capture
// needs no edit here. Each test names the money-safety property it proves.

func paid2Fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/paid2/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fixtureData is one capture's data object.
func fixtureData(t *testing.T, body string) map[string]any {
	t.Helper()
	var doc struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Data
}

// switchable answers with whichever body is current: the same resource at a
// later moment of its own lifecycle.
type switchable struct {
	mu   sync.Mutex
	body string
}

func (s *switchable) set(b string) { s.mu.Lock(); s.body = b; s.mu.Unlock() }
func (s *switchable) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, _ = w.Write([]byte(s.body))
	}
}

const msConfig = `
resource "vpsgb_managed_service" "mon" {
  plan             = "monitoring"
  quantity         = %d
  options          = { telemetry = "logs" }
  company_name     = "Bob Fakekit Ltd"
  contact_name     = "Bob Fakekit"
  contact_email    = "bob@example.com"
  client_reference = %q
  tags             = { env = "it" }
  group            = "it-group"
  %s
}
`

// TestPaidManagedServiceCreateChangeCancel proves, in one lifecycle: the plan
// shows the price; the create accepts exactly it; a quantity change is priced
// AT PLAN from the change quote and the PATCH accepts exactly that new price;
// and with on_destroy = "cancel", destroy cancels it (with the id as
// confirmation), once -- leaving state only because billing is confirmed
// stopped. One order, one change, one cancellation.
func TestPaidManagedServiceCreateChangeCancel(t *testing.T) {
	create := paid2Fixture(t, "create-managed_service")
	patched := paid2Fixture(t, "patch-managed_service")
	d := fixtureData(t, create)
	id, cref := d["id"].(string), d["client_reference"].(string)
	get := &switchable{body: create}
	var creates, patches, cancels int
	var mu sync.Mutex
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"POST /quotes": func(w http.ResponseWriter, r *http.Request) {
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["managed_service_id"] == id {
				if b["quantity"] != float64(5) || b["plan"] != "monitoring" {
					t.Errorf("change quote body: %v", b)
				}
				_, _ = w.Write([]byte(paid2Fixture(t, "quote-change-managed_service")))
				return
			}
			if b["quantity"] != float64(3) || b["plan"] != "monitoring" || b["options"].(map[string]any)["telemetry"] != "logs" {
				t.Errorf("quote body: %v", b)
			}
			_, _ = w.Write([]byte(paid2Fixture(t, "quote-managed_service")))
		},
		"POST /managed-services": func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			creates++
			mu.Unlock()
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			acc, _ := b["accept"].(map[string]any)
			if r.Header.Get("Idempotency-Key") == "" || acc["due_now"] != "25.50" || acc["recurring"] != "25.50" || acc["period"] != "month" ||
				b["quantity"] != float64(3) || b["company_name"] != "Bob Fakekit Ltd" || b["plan"] != "monitoring" {
				t.Errorf("create body not the planned price/inputs: %v", b)
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(create))
		},
		"GET /managed-services/" + id: get.handler(),
		"PATCH /managed-services/" + id: func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			patches++
			mu.Unlock()
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			acc, _ := b["accept"].(map[string]any)
			if r.Header.Get("Idempotency-Key") == "" || acc["recurring"] != "42.50" || acc["currency"] != "GBP" || acc["period"] != "month" || b["quantity"] != float64(5) {
				t.Errorf("PATCH body not the planned new price: key %q body %v", r.Header.Get("Idempotency-Key"), b)
			}
			get.set(patched)
			_, _ = w.Write([]byte(patched))
		},
		"POST /managed-services/" + id + "/actions/cancel": func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			cancels++
			mu.Unlock()
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["confirm"] != id || r.Header.Get("Idempotency-Key") == "" {
				t.Errorf("cancel body: %v", b)
			}
			c := paid2Fixture(t, "cancel-managed_service")
			get.set(c)
			_, _ = w.Write([]byte(c))
		},
	})
	cfg := providerBlock(srv.URL, testToken)
	addr := "vpsgb_managed_service.mon"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg + fmtS(msConfig, 3, cref, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact("25.50")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("id"), knownvalue.StringExact(id)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("options"), knownvalue.MapExact(map[string]knownvalue.Check{"telemetry": knownvalue.StringExact("logs")})),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("cancellation").AtMapKey("self_service"), knownvalue.Bool(false)),
				},
			},
			{
				// The bill changes: priced at plan, accepted exactly at apply.
				Config: cfg + fmtS(msConfig, 5, cref, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact("42.50")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("quantity"), knownvalue.Int64Exact(5)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("status"), knownvalue.StringExact("active")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("cancellation").AtMapKey("self_service"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("pending_change"), knownvalue.Null()),
				},
			},
			{
				// A company name is fixed: a plan-time error, never a second order.
				Config:      cfg + strings.Replace(fmtS(msConfig, 5, cref, ""), "Bob Fakekit Ltd", "Other Ltd", 1),
				ExpectError: regexp.MustCompile(`company_name cannot be changed on an existing managed service`),
			},
			{
				// Without on_destroy = "cancel" a destroy plan is refused.
				Config:      cfg,
				ExpectError: regexp.MustCompile(`on_destroy is not set to "cancel"`),
			},
			{Config: cfg + fmtS(msConfig, 5, cref, `on_destroy = "cancel"`)},
			// Destroy: cancels it, and it leaves state (billing confirmed stopped).
			{Config: cfg},
		},
	})
	if creates != 1 || patches != 1 || cancels != 1 {
		t.Fatalf("creates %d patches %d cancels %d, want 1 each", creates, patches, cancels)
	}
}

// TestPaidManagedServiceDestroyBeforeActive proves on_destroy = "cancel" is
// not a way round "cancellation is self-service only once active": a destroy
// plan of a service still awaiting payment is refused before anything is
// touched.
func TestPaidManagedServiceDestroyBeforeActive(t *testing.T) {
	create := paid2Fixture(t, "create-managed_service")
	d := fixtureData(t, create)
	id, cref := d["id"].(string), d["client_reference"].(string)
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                    tokenOK,
		"POST /quotes":                  jsonBody(200, paid2Fixture(t, "quote-managed_service")),
		"POST /managed-services":        jsonBody(201, create),
		"GET /managed-services/" + id:   jsonBody(200, create),
		"PATCH /managed-services/" + id: func(w http.ResponseWriter, r *http.Request) { t.Error("no PATCH expected") },
	})
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + fmtS(msConfig, 3, cref, `on_destroy = "cancel"`)},
			{Config: cfg, ExpectError: regexp.MustCompile(`cannot be cancelled through the API yet`)},
			{Config: cfg + `removed {
  from = vpsgb_managed_service.mon
  lifecycle { destroy = false }
}
`},
		},
	})
}

// TestPaidManagedServiceChangeRecordedNotBilledYet proves the 202 path: a
// change the ledger has not taken yet is reported (pending_change), the
// configuration is satisfied (no perpetual diff), and another change is
// refused at plan -- never queued behind the first.
func TestPaidManagedServiceChangeRecordedNotBilledYet(t *testing.T) {
	active := paid2Fixture(t, "patch-managed_service")
	pending := paid2Fixture(t, "patch-pending-managed_service")
	d := fixtureData(t, active)
	id, cref := d["id"].(string), d["client_reference"].(string)
	get := &switchable{body: active}
	var patches int
	inFlight := `{"data":{"type":"managed_service","lines":[],"due_now":null,"recurring":null,"period":null,"tax":{"charged":false,"statement":"x"},` +
		`"orderable":false,"unavailable_reason":"change_in_flight","unavailable_message":"A plan change is already waiting to be applied.",` +
		`"starts":{"first_charge":null,"recurring":"next_invoice"},"cancellation":{"self_service":true,"notice_days":30,"terms_url":null}}}`
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"POST /quotes": func(w http.ResponseWriter, r *http.Request) {
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			switch {
			case b["managed_service_id"] == nil:
				_, _ = w.Write([]byte(strings.ReplaceAll(paid2Fixture(t, "quote-managed_service"), `"25.50"`, `"42.50"`)))
			case b["quantity"] == float64(2):
				_, _ = w.Write([]byte(strings.ReplaceAll(paid2Fixture(t, "quote-change-managed_service"), `"42.50"`, `"17.00"`)))
			default:
				_, _ = w.Write([]byte(inFlight))
			}
		},
		"POST /managed-services":      jsonBody(201, active),
		"GET /managed-services/" + id: get.handler(),
		"PATCH /managed-services/" + id: func(w http.ResponseWriter, r *http.Request) {
			patches++
			get.set(pending)
			w.WriteHeader(202)
			_, _ = w.Write([]byte(pending))
		},
	})
	cfg := providerBlock(srv.URL, testToken)
	addr := "vpsgb_managed_service.mon"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + fmtS(msConfig, 5, cref, "")},
			{
				Config: cfg + fmtS(msConfig, 2, cref, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("quantity"), knownvalue.Int64Exact(2)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact("17.00")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("pending_change").AtMapKey("quantity"), knownvalue.Int64Exact(2)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("pending_change").AtMapKey("recurring"), knownvalue.StringExact("17.00")),
				},
			},
			{
				// The read gives back what it is becoming: no diff.
				Config:           cfg + fmtS(msConfig, 2, cref, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				Config:      cfg + fmtS(msConfig, 3, cref, ""),
				ExpectError: regexp.MustCompile(`(?s)This change cannot be made now.*change_in_flight`),
			},
			{Config: cfg + `removed {
  from = vpsgb_managed_service.mon
  lifecycle { destroy = false }
}
`},
		},
	})
	if patches != 1 {
		t.Fatalf("PATCHes %d, want 1", patches)
	}
}

// TestPaidManagedServiceChangePriceMovedAtApply proves a change whose price
// moved after the plan is refused by the API's 409 and reported as "nothing
// was changed" -- never billed at the new price.
func TestPaidManagedServiceChangePriceMovedAtApply(t *testing.T) {
	active := paid2Fixture(t, "patch-managed_service")
	d := fixtureData(t, active)
	id, cref := d["id"].(string), d["client_reference"].(string)
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"POST /quotes": func(w http.ResponseWriter, r *http.Request) {
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["managed_service_id"] == nil {
				_, _ = w.Write([]byte(strings.ReplaceAll(paid2Fixture(t, "quote-managed_service"), `"25.50"`, `"42.50"`)))
				return
			}
			_, _ = w.Write([]byte(paid2Fixture(t, "quote-change-managed_service")))
		},
		"POST /managed-services":      jsonBody(201, active),
		"GET /managed-services/" + id: jsonBody(200, active),
		"PATCH /managed-services/" + id: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(409)
			_, _ = w.Write([]byte(paid2Fixture(t, "price-changed-change-managed_service")))
		},
	})
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + fmtS(msConfig, 5, cref, "")},
			{Config: cfg + fmtS(msConfig, 6, cref, ""), ExpectError: regexp.MustCompile(`The price changed: nothing was changed`)},
			{Config: cfg + `removed {
  from = vpsgb_managed_service.mon
  lifecycle { destroy = false }
}
`},
		},
	})
}
