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

func TestGameServerPlansDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":             tokenOK,
		"GET /game-server-plans": captured(t, "open/game-server-plans.json"),
	})
	ds := "data.vpsgb_game_server_plans.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_game_server_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans"), knownvalue.ListSizeExact(6)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(0), knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"code": knownvalue.StringExact("gh-2"), "vcpu": knownvalue.Float64Exact(1), "memory_mb": knownvalue.Int64Exact(2048),
					"storage_gb": knownvalue.Int64Exact(20), "orderable": knownvalue.Bool(true),
				})),
			},
		}},
	})
}

func TestAccCatalogueGameServerPlans(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	ds := "data.vpsgb_game_server_plans.all"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_game_server_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(5).AtMapKey("code"), knownvalue.StringExact("gh-16")),
			},
		}},
	})
}
