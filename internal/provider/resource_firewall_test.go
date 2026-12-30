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

// firewallFake answers GET/PUT /firewall from the captured GET (the defaults,
// nothing of the customer's); a PUT replaces `rules` and `default_rules` as
// the API does and leaves the captured effective rules as they were.
func firewallFake(t *testing.T, start string) (map[string]http.HandlerFunc, *recorder) {
	cur := capturedData(t, start)
	var mu sync.Mutex
	rec := newRecorder()
	return map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /firewall": func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			writeData(w, 200, cur)
		},
		"PUT /firewall": func(w http.ResponseWriter, r *http.Request) {
			b := rec.take("PUT", r)
			mu.Lock()
			defer mu.Unlock()
			cur["rules"] = b["rules"]
			cur["default_rules"] = b["default_rules"]
			writeData(w, 200, cur)
		},
	}, rec
}

func TestFirewallResource_unit(t *testing.T) {
	routes, rec := firewallFake(t, "firewall-get")
	srv := fakeAPI(t, routes)
	res := "vpsgb_firewall.account"
	cfg := func(body string) string {
		return providerBlock(srv.URL, testToken) + `resource "vpsgb_firewall" "account" {
` + body + `
}`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(`rule {
    protocol    = "tcp"
    port        = "22"
    sources     = ["192.0.2.0/24"]
    description = "office"
  }
  rule {
    protocol = "tcp"
    port     = "80-81"
    sources  = ["203.0.113.0/24", "198.51.100.0/24"]
  }`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("id"), knownvalue.StringExact("account")),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("default_rules"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("rule"), knownvalue.SetSizeExact(2)),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("effective_rules"), knownvalue.ListSizeExact(6)),
				},
			},
			{
				// The SSH source changes: an in-place update, one PUT.
				Config: cfg(`rule {
    protocol    = "tcp"
    port        = "22"
    sources     = ["192.0.2.0/25"]
    description = "office"
  }
  default_rules = false`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate)}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("default_rules"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("rule"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.ObjectExact(map[string]knownvalue.Check{
							"protocol": knownvalue.StringExact("tcp"), "port": knownvalue.StringExact("22"),
							"sources":     knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("192.0.2.0/25")}),
							"description": knownvalue.StringExact("office")})})),
				},
			},
			{ResourceName: res, ImportState: true, ImportStateId: "account", ImportStateVerify: true},
		},
	})
	puts := rec.all("PUT")
	last := puts[len(puts)-1]
	if last["default_rules"] != true || len(last["rules"].([]any)) != 0 {
		t.Errorf("destroy must PUT no rules with the defaults ON (never a lockout); sent %v", last)
	}
	// Sources go out sorted, and ICMP-less rules carry their port.
	if !strings.Contains(mustJSON(puts[0]), `"sources":["198.51.100.0/24","203.0.113.0/24"]`) {
		t.Errorf("create sent %s", mustJSON(puts[0]))
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestFirewallResource_refusesToDeleteRulesItWasNotGiven(t *testing.T) {
	routes, rec := firewallFake(t, "firewall-put") // the account already has three rules of the customer's
	srv := fakeAPI(t, routes)
	base := providerBlock(srv.URL, testToken) + `resource "vpsgb_firewall" "account" {
  rule {
    protocol = "tcp"
    port     = "22"
    sources  = ["192.0.2.0/24"]
    description = "office"
  }
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: base + `}`, ExpectError: regexp.MustCompile(`(?s)would delete them.*icmp all ports from 203.0.113.0/24.*tcp port 80-81`)},
			{Config: base + `  replace_existing_rules = true
}`, ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("vpsgb_firewall.account", tfjsonpath.New("rule"), knownvalue.SetSizeExact(1))}},
		},
	})
	if n := len(rec.all("PUT")); n != 2 { // the opted-in create, then the destroy; never the refused create
		t.Errorf("want 2 PUTs, got %d", n)
	}
}

func TestFirewallResource_refusedAtPlan(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK})
	for _, c := range []struct{ rule, want string }{
		{`protocol = "tcp"` + "\n" + `port = "022"` + "\n" + `sources = ["192.0.2.0/24"]`, `write "22"`},
		{`protocol = "tcp"` + "\n" + `port = "22-22"` + "\n" + `sources = ["192.0.2.0/24"]`, `write "22"`},
		{`protocol = "tcp"` + "\n" + `port = "80-22"` + "\n" + `sources = ["192.0.2.0/24"]`, `runs backwards`},
		{`protocol = "tcp"` + "\n" + `port = "22"` + "\n" + `sources = ["192.0.2.7/24"]`, `write "192.0.2.0/24"`},
		{`protocol = "tcp"` + "\n" + `port = "22"` + "\n" + `sources = ["2001:db8::/64"]`, `not an IPv4 CIDR`},
		{`protocol = "icmp"` + "\n" + `port = "8"` + "\n" + `sources = ["192.0.2.0/24"]`, `Omit port on an icmp rule`},
		{`protocol = "udp"` + "\n" + `sources = ["192.0.2.0/24"]`, `needs a port`},
		{`protocol = "gre"` + "\n" + `sources = ["192.0.2.0/24"]`, `one of: tcp, udp, icmp`},
		{`protocol = "tcp"` + "\n" + `port = "22"` + "\n" + `sources = []`, `at least one source`},
		{`protocol = "tcp"` + "\n" + `port = "22"` + "\n" + `sources = ["192.0.2.0/24"]` + "\n" + `description = " x"`, `No space at either end`},
	} {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviderFactories,
			Steps: []resource.TestStep{{
				Config:      providerBlock(srv.URL, testToken) + "resource \"vpsgb_firewall\" \"x\" {\n  rule {\n" + c.rule + "\n  }\n}",
				ExpectError: regexp.MustCompile(regexp.QuoteMeta(c.want)),
			}},
		})
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `resource "vpsgb_firewall" "x" {
  rule {
    protocol = "tcp"
    port     = "22"
    sources  = ["192.0.2.0/24"]
  }
  rule {
    protocol = "tcp"
    port     = "22"
    sources  = ["198.51.100.0/24"]
  }
}`,
			ExpectError: regexp.MustCompile(`write\s+one\s+block\s+with\s+all\s+their\s+sources`),
		}},
	})
}

// The API's own 422, as captured, is reported with its pointers in the text.
func TestFirewallResource_apiRefusal(t *testing.T) {
	routes, _ := firewallFake(t, "firewall-get")
	routes["PUT /firewall"] = jsonBody(422, string(capturedWrite(t, "firewall-422")))
	srv := fakeAPI(t, routes)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `resource "vpsgb_firewall" "x" {
  rule {
    protocol = "tcp"
    port     = "22"
    sources  = ["192.0.2.0/24"]
  }
}`,
			ExpectError: regexp.MustCompile(`/rules/0/sources/0: send 192.0.2.0/24`),
		}},
	})
}

// serverFirewallFake: GET /servers/{id} says provisioning twice, then active
// (Create must wait); GET/PUT /servers/{id}/firewall from the captures.
func serverFirewallFake(t *testing.T) (map[string]http.HandlerFunc, *recorder, string, *int) {
	cur := capturedData(t, "server-firewall-empty")
	id := cur["server_id"].(string)
	var server map[string]any
	var env struct {
		Data map[string]any `json:"data"`
	}
	b, _ := os.ReadFile("testdata/servers/server-get.json")
	_ = json.Unmarshal(b, &env)
	server = env.Data
	server["id"] = id
	var mu sync.Mutex
	polls := 0
	rec := newRecorder()
	route := "/servers/" + id + "/firewall"
	return map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /servers/" + id: func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			polls++
			s := map[string]any{}
			for k, v := range server {
				s[k] = v
			}
			if polls <= 2 {
				s["status"], s["state"] = "provisioning", nil
			}
			writeData(w, 200, s)
		},
		"GET " + route: func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			writeData(w, 200, cur)
		},
		"PUT " + route: func(w http.ResponseWriter, r *http.Request) {
			b := rec.take("PUT", r)
			mu.Lock()
			defer mu.Unlock()
			cur["rules"] = b["rules"]
			cur["attached"] = len(b["rules"].([]any)) > 0
			writeData(w, 200, cur)
		},
	}, rec, id, &polls
}

func TestServerFirewallResource_unit(t *testing.T) {
	routes, rec, id, polls := serverFirewallFake(t)
	srv := fakeAPI(t, routes)
	res := "vpsgb_server_firewall.db"
	want := capturedData(t, "server-firewall-put")["rules"].([]any)[0].(map[string]any)
	cfg := func(port string) string {
		return providerBlockFast(srv.URL, testToken) + `resource "vpsgb_server_firewall" "db" {
  server_id = "` + id + `"
  rule {
    protocol    = "tcp"
    port        = "` + port + `"
    sources     = ["` + want["sources"].([]any)[0].(string) + `"]
    description = "postgres"
  }
}`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg("5432"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("id"), knownvalue.StringExact(id)),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("attached"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("rule"), knownvalue.SetSizeExact(1)),
				},
			},
			{
				Config: cfg("5433"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate)}},
			},
			{ResourceName: res, ImportState: true, ImportStateId: id, ImportStateVerify: true},
		},
	})
	if *polls < 3 {
		t.Errorf("create did not wait for the server to be active: %d polls", *polls)
	}
	puts := rec.all("PUT")
	if last := puts[len(puts)-1]; len(last["rules"].([]any)) != 0 {
		t.Errorf("destroy must PUT no rules, sent %v", last)
	}
}

// TestAccWritesFirewall runs against a test instance: alice's account firewall and her active server's own
// firewall, through create, update, import and destroy.
func TestAccWritesFirewall(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	cfg := func(ssh, pg string, defaults bool) string {
		d := "true"
		if !defaults {
			d = "false"
		}
		// replace_existing_rules: the account (and the server) may already
		// carry rules from other fixtures.
		return accChain + `
resource "vpsgb_firewall" "acc" {
  default_rules          = ` + d + `
  replace_existing_rules = true
  rule {
    protocol    = "tcp"
    port        = "22"
    sources     = ["` + ssh + `"]
    description = "office"
  }
  rule {
    protocol = "icmp"
    sources  = ["203.0.113.0/24", "198.51.100.0/24"]
  }
}
resource "vpsgb_server_firewall" "acc" {
  server_id              = local.server_id
  replace_existing_rules = true
  rule {
    protocol = "tcp"
    port     = "` + pg + `"
    sources  = ["192.0.2.0/24"]
  }
}`
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg("192.0.2.0/24", "5432", true),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("vpsgb_firewall.acc", tfjsonpath.New("rule"), knownvalue.SetSizeExact(2)),
					statecheck.ExpectKnownValue("vpsgb_firewall.acc", tfjsonpath.New("default_rules"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue("vpsgb_server_firewall.acc", tfjsonpath.New("attached"), knownvalue.Bool(true)),
				},
			},
			{
				Config: cfg("192.0.2.0/25", "5433", false),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("vpsgb_firewall.acc", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("vpsgb_server_firewall.acc", plancheck.ResourceActionUpdate)}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("vpsgb_firewall.acc", tfjsonpath.New("default_rules"), knownvalue.Bool(false)),
				},
			},
			{ResourceName: "vpsgb_firewall.acc", ImportState: true, ImportStateId: "account", ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"replace_existing_rules"}},
			// effective_rules includes the ACCOUNT's rules, which the other
			// resource changed in the same apply (in parallel), so the server's
			// copy in state is legitimately older than a fresh import's.
			{ResourceName: "vpsgb_server_firewall.acc", ImportState: true, ImportStateIdFunc: stateID("vpsgb_server_firewall.acc"),
				ImportStateVerify: true, ImportStateVerifyIgnore: []string{"effective_rules", "replace_existing_rules"}},
		},
	})
}
