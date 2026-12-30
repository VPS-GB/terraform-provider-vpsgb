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

func TestRegionsDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":   tokenOK,
		"GET /regions": jsonBody(200, `{"data":[{"id":"lon1","name":"London","city":"London","country":"United Kingdom"}],"meta":{"pagination":{"next_cursor":null,"total":1}}}`),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, "vgb_abcdefghijklmnop_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA") + `data "vpsgb_regions" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_regions.all", tfjsonpath.New("regions"), knownvalue.ListExact([]knownvalue.Check{
					knownvalue.ObjectExact(map[string]knownvalue.Check{
						"id":      knownvalue.StringExact("lon1"),
						"name":    knownvalue.StringExact("London"),
						"city":    knownvalue.StringExact("London"),
						"country": knownvalue.StringExact("United Kingdom"),
					}),
				})),
			},
		}},
	})
}

// Public data source: works with no token at all.
func TestRegionsDataSource_noToken(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /regions": jsonBody(200, `{"data":[{"id":"lon1","name":"London","city":"London","country":"United Kingdom"}],"meta":{"pagination":{"next_cursor":null,"total":1}}}`),
	})
	t.Setenv("VPSGB_TOKEN", "")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
provider "vpsgb" {
  endpoint = "` + srv.URL + `/api/v1"
}
data "vpsgb_regions" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_regions.all", tfjsonpath.New("regions").AtSliceIndex(0).AtMapKey("id"), knownvalue.StringExact("lon1")),
			},
		}},
	})
}

func TestAccRegionsDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_regions" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_regions.all", tfjsonpath.New("regions").AtSliceIndex(0).AtMapKey("id"), knownvalue.StringExact("lon1")),
			},
		}},
	})
}
