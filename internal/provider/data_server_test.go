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

func TestServerDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                      tokenOK,
		"GET /servers/VPSGB-VPS-F6S62322": capturedServers(t, "server-get"),
		"GET /servers/VPSGB-VPS-NOSUCH01": jsonBody(404, `{"error":{"code":"not_found","message":"There is no such server.","details":null,"request_id":"r"}}`),
	})
	ds := "data.vpsgb_server.web"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_server" "web" { id = "VPSGB-VPS-F6S62322" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("name"), knownvalue.StringExact("alice-web-1")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plan"), knownvalue.StringExact("AB-1.1")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("status"), knownvalue.StringExact("active")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("state"), knownvalue.StringExact("running")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("memory_mb"), knownvalue.Int64Exact(1024)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("vcpu"), knownvalue.Float64Exact(1)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("cpu_share"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("required_action"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("addresses").AtSliceIndex(0).AtMapKey("scope"), knownvalue.StringExact("private")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"amount": knownvalue.StringExact("5.00"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.StringExact("month")})),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("price").AtMapKey("due_now").AtMapKey("period"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("cancellation").AtMapKey("self_service"), knownvalue.Bool(false)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("group"), knownvalue.StringExact("web")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("tags"), knownvalue.MapExact(map[string]knownvalue.Check{"env": knownvalue.StringExact("prod")})),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("created_at"), knownvalue.StringExact("2026-10-16T08:46:13Z")),
			},
		}, {
			Config:      providerBlock(srv.URL, testToken) + `data "vpsgb_server" "x" { id = "VPSGB-VPS-NOSUCH01" }`,
			ExpectError: regexp.MustCompile(`not_found`),
		}},
	})
}

func TestAccServersServerDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: accChain + `data "vpsgb_server" "one" { id = local.server_id }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_server.one", tfjsonpath.New("state"), knownvalue.StringExact("running")),
				statecheck.ExpectKnownValue("data.vpsgb_server.one", tfjsonpath.New("region"), knownvalue.StringExact("lon1")),
				statecheck.ExpectKnownValue("data.vpsgb_server.one", tfjsonpath.New("price").AtMapKey("recurring").AtMapKey("currency"), knownvalue.StringExact("GBP")),
			},
		}},
	})
}
