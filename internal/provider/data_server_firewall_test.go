package provider

import (
	"net/http"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestServerFirewallDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK, "GET /servers/VPSGB-VPS-F6S62322/firewall": capturedServers(t, "server-firewall")})
	ds := "data.vpsgb_server_firewall.web"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_server_firewall" "web" { server_id = "VPSGB-VPS-F6S62322" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("attached"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("rules"), knownvalue.ListExact([]knownvalue.Check{knownvalue.ObjectExact(map[string]knownvalue.Check{
					"protocol": knownvalue.StringExact("tcp"), "port": knownvalue.StringExact("5432"),
					"sources": knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("10.128.1.0/24")}), "description": knownvalue.Null(),
				})})),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("effective_rules"), knownvalue.ListSizeExact(12)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("effective_rules").AtSliceIndex(11).AtMapKey("firewall"), knownvalue.StringExact("server")),
			},
		}},
	})
}

func TestAccServersServerFirewallDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: accChain + `data "vpsgb_server_firewall" "one" { server_id = local.server_id }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_server_firewall.one", tfjsonpath.New("attached"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue("data.vpsgb_server_firewall.one", tfjsonpath.New("rules"), knownvalue.ListSizeExact(1)),
			},
		}},
	})
}
