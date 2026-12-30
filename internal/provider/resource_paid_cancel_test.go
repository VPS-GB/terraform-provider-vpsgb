package provider

import (
	"encoding/json"
	"net/http"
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

// Cancelling through terraform destroy, and the resources that arrived with
// it: public addresses, Bastions, reverse DNS and SFTP addresses. The bodies
// not captured from a test instance are built here to the published schema.

// withData returns a captured body with some data fields changed.
func withData(t *testing.T, body string, set map[string]any) string {
	t.Helper()
	d := fixtureData(t, body)
	for k, v := range set {
		d[k] = v
	}
	b, _ := json.Marshal(map[string]any{"data": d})
	return string(b)
}

func selfService(v bool) map[string]any {
	return map[string]any{"self_service": v, "notice_days": 7, "terms_url": nil}
}

// orderFake is one paid order: created, read, and ended by the actions the
// test allows, each of which moves it to the body given. Anything else fails.
type orderFake struct {
	mu      sync.Mutex
	body    string            // what a GET answers
	after   map[string]string // action name -> the body it answers with, and every GET after it
	creates []map[string]any
	quotes  []map[string]any
	actions []string // "<name> <body>"
}

func (f *orderFake) routes(t *testing.T, collection, id, quote string) map[string]http.HandlerFunc {
	read := func(r *http.Request) map[string]any {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		return b
	}
	h := map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"POST /quotes": func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.quotes = append(f.quotes, read(r))
			_, _ = w.Write([]byte(quote))
		},
		"POST " + collection: func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.creates = append(f.creates, read(r))
			w.WriteHeader(201)
			_, _ = w.Write([]byte(f.body))
		},
		"GET " + collection + "/" + id: func(w http.ResponseWriter, _ *http.Request) {
			f.mu.Lock()
			defer f.mu.Unlock()
			_, _ = w.Write([]byte(f.body))
		},
	}
	for _, a := range []string{"cancel", "release", "delete"} {
		h["POST "+collection+"/"+id+"/actions/"+a] = func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if r.Header.Get("Idempotency-Key") == "" {
				t.Errorf("%s sent without an Idempotency-Key", a)
			}
			b, _ := json.Marshal(read(r))
			f.actions = append(f.actions, a+" "+string(b))
			next, ok := f.after[a]
			if !ok {
				t.Errorf("unexpected action %s", a)
				w.WriteHeader(500)
				return
			}
			f.body = next
			_, _ = w.Write([]byte(next))
		}
	}
	return h
}

const serverID = "VPSGB-VPS-H4RK464E"

func serverWith(extra string) string {
	return strings.Replace(fmtS(serverConfig, "AG-2.8"), "group            = \"it-group\"", "group            = \"it-group\"\n"+extra, 1)
}

// TestPaidServerCancelOnDestroy proves a live server is cancelled only when
// the configuration says so: refused by default; with on_destroy = "cancel"
// one cancel, confirmed with the server's own id, and it leaves state.
func TestPaidServerCancelOnDestroy(t *testing.T) {
	live := withData(t, paidFixture(t, "get-server"), map[string]any{"status": "active", "status_reason": nil, "cancellation": selfService(true)})
	f := &orderFake{body: live, after: map[string]string{
		"cancel": withData(t, live, map[string]any{"status": "cancelling", "cancellation": selfService(false)})}}
	srv := fakeAPI(t, f.routes(t, "/servers", serverID, paidFixture(t, "quote-server")))
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + serverWith("")},
			{Config: cfg, ExpectError: regexp.MustCompile(`on_destroy is not set to "cancel"`)},
			{Config: cfg + serverWith(`on_destroy = "cancel"`)},
			{Config: cfg},
		},
	})
	if len(f.creates) != 1 || len(f.actions) != 1 || f.actions[0] != `cancel {"confirm":"`+serverID+`"}` {
		t.Fatalf("creates %d, actions %q", len(f.creates), f.actions)
	}
}

// TestPaidServerReplaceNeverCancels proves the way round the destroy plan is
// closed: a tainted server is destroyed as half of a replacement, which no
// destroy plan ever sees. Without on_destroy = "cancel" it is still refused,
// and no second one is bought.
func TestPaidServerReplaceNeverCancels(t *testing.T) {
	live := withData(t, paidFixture(t, "get-server"), map[string]any{"status": "active", "status_reason": nil, "cancellation": selfService(true)})
	f := &orderFake{body: live}
	srv := fakeAPI(t, f.routes(t, "/servers", serverID, paidFixture(t, "quote-server")))
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + serverWith("")},
			{Config: cfg + serverWith(""), Taint: []string{"vpsgb_server.web"}, ExpectError: regexp.MustCompile(`on_destroy`)},
			{Config: cfg + serverRemoved},
		},
	})
	if len(f.creates) != 1 || len(f.actions) != 0 {
		t.Fatalf("creates %d, actions %q; want 1 and none", len(f.creates), f.actions)
	}
}

// TestPaidServerAlreadyCancelling proves a server cancelled elsewhere (the
// portal) is let go by a destroy without a second cancel, which the API
// would refuse.
func TestPaidServerAlreadyCancelling(t *testing.T) {
	live := withData(t, paidFixture(t, "get-server"), map[string]any{"status": "active", "status_reason": nil, "cancellation": selfService(true)})
	f := &orderFake{body: live}
	srv := fakeAPI(t, f.routes(t, "/servers", serverID, paidFixture(t, "quote-server")))
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + serverWith(`on_destroy = "cancel"`)},
			{PreConfig: func() {
				f.mu.Lock()
				defer f.mu.Unlock()
				f.body = withData(t, live, map[string]any{"status": "cancelling", "cancellation": selfService(false)})
			}, Config: cfg},
		},
	})
	if len(f.actions) != 0 {
		t.Fatalf("actions %q, want none", f.actions)
	}
}

// TestPaidServerApp proves app reaches the order and not the quote (it is
// free, and the quote endpoint does not take it), and that it is fixed after.
func TestPaidServerApp(t *testing.T) {
	f := &orderFake{body: paidFixture(t, "get-server")}
	srv := fakeAPI(t, f.routes(t, "/servers", serverID, paidFixture(t, "quote-server")))
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + serverWith(`app = "docker"`)},
			{Config: cfg + serverRemoved},
		},
	})
	if len(f.creates) != 1 || f.creates[0]["app"] != "docker" {
		t.Fatalf("creates %v", f.creates)
	}
	for _, q := range f.quotes {
		if _, ok := q["app"]; ok {
			t.Fatalf("app sent to the quote: %v", q)
		}
	}
}

// -- public addresses ------------------------------------------------------------

const (
	pipID     = "VPSGB-PIP-7K2M9QX4"
	bastionID = "VPSGB-BAS-7K2M9QX4"
)

// simpleQuote is a quote for one monthly item at 3.00, first month up front.
func simpleQuote(t *testing.T, typ string) string {
	q := fixtureData(t, paidFixture(t, "quote-load_balancer"))
	q["type"], q["cancellation"] = typ, selfService(true)
	b, _ := json.Marshal(map[string]any{"data": q})
	return string(b)
}

func publicIPBody(t *testing.T, set map[string]any) string {
	d := map[string]any{
		"type": "public_ip", "name": nil, "id": pipID, "target_type": "server", "server_id": serverID, "load_balancer_id": nil,
		"address": nil, "reverse_dns": map[string]any{"hostname": nil, "status": "none"}, "released_at": nil,
		"cancellation": selfService(true), "status": "awaiting_customer", "status_reason": "payment",
	}
	for k, v := range set {
		d[k] = v
	}
	return orderBody(t, d)
}

func bastionBody(t *testing.T, set map[string]any) string {
	d := map[string]any{"type": "bastion", "name": nil, "id": bastionID, "address": nil, "bastion_public_key": nil, "deleted_at": nil,
		"cancellation": selfService(true), "status": "awaiting_customer", "status_reason": "payment"}
	for k, v := range set {
		d[k] = v
	}
	return orderBody(t, d)
}

// orderBody lays an order's own fields over the fields every order has,
// taken from a captured load balancer.
func orderBody(t *testing.T, set map[string]any) string {
	src := fixtureData(t, paidFixture(t, "get-load_balancer"))
	d := map[string]any{}
	for _, k := range []string{"status_message", "created_at", "activated_at", "price", "payment", "region"} {
		d[k] = src[k]
	}
	d["client_reference"], d["group"], d["tags"] = nil, nil, map[string]any{}
	for k, v := range set {
		d[k] = v
	}
	b, _ := json.Marshal(map[string]any{"data": d})
	return string(b)
}

const publicIPConfig = `
resource "vpsgb_public_ip" "web" {
  server_id  = "VPSGB-VPS-H4RK464E"
  on_destroy = "cancel"
}
`

// TestPaidPublicIPOrderedAndReleased proves the order carries the fixed plan
// in its quote and the target in its body, the address appears once it is
// attached, and a destroy releases it, confirmed with the address itself.
func TestPaidPublicIPOrderedAndReleased(t *testing.T) {
	live := publicIPBody(t, map[string]any{"status": "active", "status_reason": nil, "address": "203.0.113.10"})
	f := &orderFake{body: publicIPBody(t, nil), after: map[string]string{
		"release": publicIPBody(t, map[string]any{"status": "cancelled", "status_reason": nil, "address": "203.0.113.10", "released_at": "2026-12-30T10:00:00Z", "cancellation": selfService(false)})}}
	srv := fakeAPI(t, f.routes(t, "/public-ips", pipID, simpleQuote(t, "public_ip")))
	cfg := providerBlock(srv.URL, testToken)
	addr := "vpsgb_public_ip.web"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + publicIPConfig, ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(addr, tfjsonpath.New("address"), knownvalue.Null()),
				statecheck.ExpectKnownValue(addr, tfjsonpath.New("server_id"), knownvalue.StringExact(serverID)),
			}},
			{PreConfig: func() { f.mu.Lock(); f.body = live; f.mu.Unlock() }, Config: cfg + publicIPConfig,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("address"), knownvalue.StringExact("203.0.113.10")),
				}},
			{ResourceName: addr, ImportState: true, ImportStateId: pipID, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"on_destroy"}, Config: cfg + publicIPConfig},
			// Moving it to another server would be a different order.
			{Config: cfg + strings.Replace(publicIPConfig, "H4RK464E", "AAAAAAAA", 1), ExpectError: regexp.MustCompile(`server_id cannot be changed`)},
			{Config: cfg},
		},
	})
	if len(f.creates) != 1 || f.creates[0]["server_id"] != serverID || f.creates[0]["accept"] == nil {
		t.Fatalf("creates %v", f.creates)
	}
	if f.quotes[0]["type"] != "public_ip" || f.quotes[0]["plan"] != "ipv4-public" {
		t.Fatalf("quote %v", f.quotes[0])
	}
	if len(f.actions) != 1 || f.actions[0] != `release {"confirm":"203.0.113.10"}` {
		t.Fatalf("actions %q", f.actions)
	}
}

// TestPaidPublicIPUnpaidWithdrawn proves an order nobody has paid is
// withdrawn with cancel (no body), not released.
func TestPaidPublicIPUnpaidWithdrawn(t *testing.T) {
	f := &orderFake{body: publicIPBody(t, nil), after: map[string]string{
		"cancel": publicIPBody(t, map[string]any{"status": "cancelled", "status_reason": nil, "cancellation": selfService(false)})}}
	srv := fakeAPI(t, f.routes(t, "/public-ips", pipID, simpleQuote(t, "public_ip")))
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    []resource.TestStep{{Config: cfg + publicIPConfig}, {Config: cfg}},
	})
	if len(f.actions) != 1 || f.actions[0] != "cancel null" {
		t.Fatalf("actions %q", f.actions)
	}
}

// TestPaidPublicIPCancelNotTakenYet proves a cancel the API answered without
// acting on (202, still unpaid) is an error and keeps the order in state: it
// could still be paid.
func TestPaidPublicIPCancelNotTakenYet(t *testing.T) {
	unpaidBody := publicIPBody(t, nil)
	f := &orderFake{body: unpaidBody, after: map[string]string{"cancel": unpaidBody}}
	srv := fakeAPI(t, f.routes(t, "/public-ips", pipID, simpleQuote(t, "public_ip")))
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + publicIPConfig},
			{Config: cfg, ExpectError: regexp.MustCompile(`(?s)not\s+cancelled\s+yet`)},
			{Config: cfg + publicIPConfig, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{Config: cfg + "removed {\n  from = vpsgb_public_ip.web\n  lifecycle { destroy = false }\n}\n"},
		},
	})
}

func TestPublicIPNeedsOneTarget(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK})
	cfg := providerBlock(srv.URL, testToken)
	one := regexp.MustCompile(`Set exactly one of server_id and\s+load_balancer_id`)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + `resource "vpsgb_public_ip" "x" {}`, ExpectError: one},
			{Config: cfg + `resource "vpsgb_public_ip" "x" {
  server_id        = "VPSGB-VPS-H4RK464E"
  load_balancer_id = "VPSGB-LBR-LY9RN7Q3"
}`, ExpectError: one},
			{Config: cfg + `resource "vpsgb_public_ip" "x" { server_id = "VPSGB-LBR-LY9RN7Q3" }`, ExpectError: regexp.MustCompile(`a server id such as`)},
		},
	})
}

// -- Bastion ---------------------------------------------------------------------

// TestPaidBastion proves a Bastion needs no inputs, shows its key once built,
// and is deleted (confirmed with its id) when destroyed.
func TestPaidBastion(t *testing.T) {
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl bastion"
	live := bastionBody(t, map[string]any{"status": "active", "status_reason": nil, "address": "10.0.0.5", "bastion_public_key": key})
	f := &orderFake{body: live, after: map[string]string{
		"delete": bastionBody(t, map[string]any{"status": "cancelling", "status_reason": nil, "cancellation": selfService(false)})}}
	srv := fakeAPI(t, f.routes(t, "/bastions", bastionID, simpleQuote(t, "bastion")))
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + `resource "vpsgb_bastion" "b" { on_destroy = "cancel" }`, ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("vpsgb_bastion.b", tfjsonpath.New("bastion_public_key"), knownvalue.StringExact(key)),
			}},
			{Config: cfg},
		},
	})
	if f.quotes[0]["plan"] != "bastion" || len(f.actions) != 1 || f.actions[0] != `delete {"confirm":"`+bastionID+`"}` {
		t.Fatalf("quote %v actions %q", f.quotes[0], f.actions)
	}
}

// -- reverse DNS -------------------------------------------------------------------

// TestPublicIPReverseDNS proves the hostname is asked for, changed in place,
// refreshed to "set", and that destroying it sends nothing.
func TestPublicIPReverseDNS(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	host, status := any(nil), "none"
	body := func() string {
		return publicIPBody(t, map[string]any{"status": "active", "address": "203.0.113.10", "reverse_dns": map[string]any{"hostname": host, "status": status}})
	}
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /public-ips/" + pipID: func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			_, _ = w.Write([]byte(body()))
		},
		"POST /public-ips/" + pipID + "/actions/request-reverse-dns": func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			var b map[string]string
			_ = json.NewDecoder(r.Body).Decode(&b)
			asked = append(asked, b["hostname"])
			host, status = b["hostname"], "requested"
			_, _ = w.Write([]byte(body()))
		},
	})
	cfg := func(h string) string {
		return providerBlock(srv.URL, testToken) + fmtS("resource \"vpsgb_public_ip_reverse_dns\" \"r\" {\n  public_ip_id = %q\n  hostname = %q\n}\n", pipID, h)
	}
	addr := "vpsgb_public_ip_reverse_dns.r"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg("Mail.example.com"), ExpectError: regexp.MustCompile(`lower case`)},
			{Config: cfg("mail.example.com"), ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(addr, tfjsonpath.New("status"), knownvalue.StringExact("requested"))}},
			{PreConfig: func() { mu.Lock(); status = "set"; mu.Unlock() }, Config: cfg("mail.example.com"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("status"), knownvalue.StringExact("set"))}},
			{ResourceName: addr, ImportState: true, ImportStateId: pipID, ImportStateVerify: true},
			{Config: cfg("www.example.com"), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)}}},
		},
	})
	if strings.Join(asked, " ") != "mail.example.com www.example.com" {
		t.Fatalf("asked for %q", asked)
	}
}

// -- SFTP addresses -----------------------------------------------------------------

func TestWebSiteSFTPAddress(t *testing.T) {
	const site = "VPSGB-WEB-7K2M9QX4"
	base := "/web-sites/" + site + "/sftp-addresses"
	var mu sync.Mutex
	entries := map[int]string{}
	next, deleted := 11, 0
	entry := func(id int) string {
		return fmtS(`{"id":%d,"cidr":%q,"created_at":"2026-12-30T10:00:00Z"}`, id, entries[id])
	}
	h := map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET " + base: func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			var l []string
			for id := range entries {
				l = append(l, entry(id))
			}
			_, _ = w.Write([]byte(`{"data":[` + strings.Join(l, ",") + `],"next_cursor":null}`))
		},
		"POST " + base: func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			var b map[string]string
			_ = json.NewDecoder(r.Body).Decode(&b)
			next++
			entries[next] = b["address"]
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"data":` + entry(next) + `}`))
		},
	}
	for _, id := range []int{12, 13} {
		h[fmtS("DELETE %s/%d", base, id)] = func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			delete(entries, id)
			deleted++
			w.WriteHeader(204)
		}
	}
	srv := fakeAPI(t, h)
	cfg := func(cidr string) string {
		return providerBlock(srv.URL, testToken) + fmtS(`
resource "vpsgb_web_site_sftp_address" "office" {
  web_site_id = %q
  cidr        = %q
}
data "vpsgb_web_site_sftp_addresses" "all" {
  web_site_id = vpsgb_web_site_sftp_address.office.web_site_id
}
`, site, cidr)
	}
	addr := "vpsgb_web_site_sftp_address.office"
	bad := regexp.MustCompile(`an IPv4 network from /24 to /32`)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg("203.0.113.10"), ExpectError: bad},
			{Config: cfg("203.0.0.0/16"), ExpectError: bad},
			{Config: cfg("203.0.113.10/24"), ExpectError: bad},
			{Config: cfg("203.0.113.10/32"), ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(addr, tfjsonpath.New("id"), knownvalue.StringExact("12")),
			}},
			{ResourceName: addr, ImportState: true, ImportStateId: site + "/12", ImportStateVerify: true},
			{Config: cfg("203.0.113.0/24"), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(addr, plancheck.ResourceActionReplace)}}},
		},
	})
	if len(entries) != 0 || deleted != 2 {
		t.Fatalf("left behind %v, deleted %d", entries, deleted)
	}
}

// -- the order lists ------------------------------------------------------------------

func TestDataPublicIPsAndBastions(t *testing.T) {
	item := func(body string) string {
		b, _ := json.Marshal(fixtureData(t, body))
		return string(b)
	}
	page := func(s string) string { return `{"data":[` + s + `],"next_cursor":null}` }
	var query string
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /public-ips": func(w http.ResponseWriter, r *http.Request) {
			query = r.URL.Query().Get("status")
			_, _ = w.Write([]byte(page(item(publicIPBody(t, map[string]any{"status": "active", "address": "203.0.113.10",
				"reverse_dns": map[string]any{"hostname": "mail.example.com", "status": "set"}})))))
		},
		"GET /bastions": jsonBody(200, page(item(bastionBody(t, map[string]any{"status": "active", "address": "10.0.0.5"})))),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `
data "vpsgb_public_ips" "all" { status = "active" }
data "vpsgb_bastions" "all" {}
`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_public_ips.all", tfjsonpath.New("public_ips").AtSliceIndex(0).AtMapKey("reverse_dns").AtMapKey("hostname"), knownvalue.StringExact("mail.example.com")),
				statecheck.ExpectKnownValue("data.vpsgb_public_ips.all", tfjsonpath.New("public_ips").AtSliceIndex(0).AtMapKey("server_id"), knownvalue.StringExact(serverID)),
				statecheck.ExpectKnownValue("data.vpsgb_bastions.all", tfjsonpath.New("bastions").AtSliceIndex(0).AtMapKey("address"), knownvalue.StringExact("10.0.0.5")),
			},
		}},
	})
	if query != "active" {
		t.Fatalf("status filter not sent: %q", query)
	}
}
