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

func TestNetworkDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK, "GET /networks": capturedServers(t, "networks")})
	ds := "data.vpsgb_network.mine"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_network" "mine" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("id"), knownvalue.StringExact("cbe4bfb3-c2fd-4631-8337-15b068631012")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("cidr"), knownvalue.StringExact("10.128.1.0/24")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("gateway_ip"), knownvalue.StringExact("10.128.1.1")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("dhcp"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("routes_to_internet"), knownvalue.Bool(false)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("server_ids"), knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("VPSGB-VPS-F6S62322")})),
			},
		}, {
			Config:      providerBlock(srv.URL, testToken) + `data "vpsgb_network" "other" { id = "nope" }`,
			ExpectError: regexp.MustCompile(`No network on this account has id nope`),
		}},
	})
}

func TestNetworkDataSource_none(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK,
		"GET /networks": jsonBody(200, `{"data":[],"meta":{"pagination":{"next_cursor":null,"total":0}}}`)})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, testToken) + `data "vpsgb_network" "mine" {}`,
			ExpectError: regexp.MustCompile(`no private network yet`),
		}},
	})
}

func TestAccServersNetworkDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			// Every one of the account's active servers is on its network, however
			// many the fixtures built.
			Config: `data "vpsgb_network" "mine" {}
data "vpsgb_servers" "active" { status = "active" }
output "every_active_server_on_it" {
  value = sort(data.vpsgb_network.mine.server_ids) == sort(data.vpsgb_servers.active.servers[*].id)
}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_network.mine", tfjsonpath.New("cidr"), knownvalue.StringRegexp(regexp.MustCompile(`^10\.128\.\d+\.0/24$`))),
				statecheck.ExpectKnownOutputValue("every_active_server_on_it", knownvalue.Bool(true)),
			},
		}},
	})
}
