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

func TestFirewallDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK, "GET /firewall": capturedServers(t, "firewall")})
	ds := "data.vpsgb_firewall.account"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_firewall" "account" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("id"), knownvalue.StringExact("account")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("default_rules"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("rules"), knownvalue.ListSizeExact(4)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("rules").AtSliceIndex(1), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"protocol":    knownvalue.StringExact("tcp"),
					"port":        knownvalue.StringExact("80"),
					"sources":     knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("198.51.100.7/32"), knownvalue.StringExact("203.0.113.0/24")}),
					"description": knownvalue.Null(),
				})),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("rules").AtSliceIndex(0).AtMapKey("port"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("effective_rules"), knownvalue.ListSizeExact(11)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("effective_rules").AtSliceIndex(0).AtMapKey("source_kind"), knownvalue.StringExact("management")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("effective_rules").AtSliceIndex(0).AtMapKey("source"), knownvalue.Null()),
			},
		}},
	})
}

func TestAccServersFirewallDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_firewall" "account" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_firewall.account", tfjsonpath.New("default_rules"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue("data.vpsgb_firewall.account", tfjsonpath.New("rules"), knownvalue.ListSizeExact(4)),
			},
		}},
	})
}
