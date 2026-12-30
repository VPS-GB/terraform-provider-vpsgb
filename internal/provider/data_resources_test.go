package provider

import (
	"net/http"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestResourcesDataSource_unitPagesAndFields(t *testing.T) {
	page1, page2 := fixture(t, "resources_page1.json"), fixture(t, "resources_page2.json")
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /resources": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("cursor") == "" {
				page1(w, r)
				return
			}
			page2(w, r)
		},
	})
	ds := "data.vpsgb_resources.all"
	ssl := tfjsonpath.New("resources").AtSliceIndex(4)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, unitToken) + `data "vpsgb_resources" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("resources"), knownvalue.ListSizeExact(8)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("resources").AtSliceIndex(7).AtMapKey("id"), knownvalue.StringExact("VPSGB-WEB-XPEE7V6Y")),
				statecheck.ExpectKnownValue(ds, ssl.AtMapKey("type"), knownvalue.StringExact("certificate")),
				statecheck.ExpectKnownValue(ds, ssl.AtMapKey("status"), knownvalue.StringExact("awaiting_customer")),
				statecheck.ExpectKnownValue(ds, ssl.AtMapKey("status_reason"), knownvalue.StringExact("domain_validation")),
				statecheck.ExpectKnownValue(ds, ssl.AtMapKey("required_action").AtMapKey("type"), knownvalue.StringExact("domain_validation")),
				statecheck.ExpectKnownValue(ds, ssl.AtMapKey("price").AtMapKey("recurring"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, ssl.AtMapKey("price").AtMapKey("due_now"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"amount": knownvalue.StringExact("19.99"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.Null()})),
				statecheck.ExpectKnownValue(ds, ssl.AtMapKey("payment"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"required": knownvalue.Bool(false), "status": knownvalue.StringExact("paid"), "method": knownvalue.StringExact("invoice"),
					"pay_url": knownvalue.Null(), "invoice_id": knownvalue.StringExact("UobC36VFfc")})),
				statecheck.ExpectKnownValue(ds, ssl.AtMapKey("cancellation"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"self_service": knownvalue.Bool(false), "notice_days": knownvalue.Null(), "terms_url": knownvalue.Null()})),
				statecheck.ExpectKnownValue(ds, ssl.AtMapKey("tags"), knownvalue.MapExact(map[string]knownvalue.Check{})),
				// The managed service: 30 days' notice.
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("resources").AtSliceIndex(2).AtMapKey("cancellation").AtMapKey("notice_days"), knownvalue.Int64Exact(30)),
				// The server: its group and tags.
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("resources").AtSliceIndex(5).AtMapKey("group"), knownvalue.StringExact("production")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("resources").AtSliceIndex(5).AtMapKey("tags"),
					knownvalue.MapExact(map[string]knownvalue.Check{"env": knownvalue.StringExact("prod")})),
			},
		}},
	})
}

func TestResourcesDataSource_unitFiltersAreSent(t *testing.T) {
	body := fixture(t, "resources_server_prod.json")
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /resources": func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("type") != "server" || q.Get("group") != "production" || len(q["tag"]) != 1 || q.Get("tag") != "env:prod" || q.Get("status") != "" {
				t.Errorf("unexpected query %s", r.URL.RawQuery)
			}
			body(w, r)
		},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, unitToken) + `data "vpsgb_resources" "prod" {
  type  = "server"
  group = "production"
  tags  = { env = "prod" }
}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_resources.prod", tfjsonpath.New("resources"), knownvalue.ListSizeExact(1)),
				statecheck.ExpectKnownValue("data.vpsgb_resources.prod", tfjsonpath.New("resources").AtSliceIndex(0).AtMapKey("name"), knownvalue.StringExact("alice-web-1")),
			},
		}},
	})
}

func TestResourceDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK, "GET /resources/VPSGB-SSL-3T3BC8EA": fixture(t, "resource_ssl.json")})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, unitToken) + `data "vpsgb_resource" "cert" { id = "VPSGB-SSL-3T3BC8EA" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_resource.cert", tfjsonpath.New("name"), knownvalue.StringExact("shop.example.com")),
				statecheck.ExpectKnownValue("data.vpsgb_resource.cert", tfjsonpath.New("required_action").AtMapKey("url"),
					knownvalue.StringExact("https://www.vpsgb.co.uk/ssl-order?ref=VPSGB-SSL-3T3BC8EA")),
				statecheck.ExpectKnownValue("data.vpsgb_resource.cert", tfjsonpath.New("created_at"), knownvalue.StringExact("2026-10-16T08:21:11Z")),
				statecheck.ExpectKnownValue("data.vpsgb_resource.cert", tfjsonpath.New("region"), knownvalue.StringExact("lon1")),
			},
		}},
	})
}

func TestResourceDataSource_notFound(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                        tokenOK,
		"GET /resources/VPSGB-VPS-ZZZZ9999": jsonBody(404, `{"error":{"code":"not_found","message":"There is no such resource.","details":null,"request_id":"r"}}`),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, unitToken) + `data "vpsgb_resource" "x" { id = "VPSGB-VPS-ZZZZ9999" }`,
			ExpectError: regexp.MustCompile(`no such resource`),
		}},
	})
}

func TestAccResourcesDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
data "vpsgb_resources" "all" {}
data "vpsgb_resources" "prod_servers" {
  type = "server"
  tags = { env = "prod" }
}
data "vpsgb_resources" "production_servers" {
  type  = "server"
  group = "production"
}
data "vpsgb_resource" "production" { id = data.vpsgb_resources.production_servers.resources[0].id }
`,
			// The fixtures put env=prod on one of alice's
			// servers and group=production on another: the server is picked by its
			// group, not by being first, so a run that also has
			// group=web on the env=prod server passes too.
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_resources.prod_servers", tfjsonpath.New("resources"), knownvalue.ListSizeExact(1)),
				statecheck.ExpectKnownValue("data.vpsgb_resources.production_servers", tfjsonpath.New("resources"), knownvalue.ListSizeExact(1)),
				statecheck.ExpectKnownValue("data.vpsgb_resource.production", tfjsonpath.New("type"), knownvalue.StringExact("server")),
				statecheck.ExpectKnownValue("data.vpsgb_resource.production", tfjsonpath.New("group"), knownvalue.StringExact("production")),
				statecheck.ExpectKnownValue("data.vpsgb_resource.production", tfjsonpath.New("status"), knownvalue.StringExact("active")),
			},
		}},
	})
}
